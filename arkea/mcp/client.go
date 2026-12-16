package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

const ClientProtocolVersion = "2025-11-25"

const maxToolListPages = 128
const maxDiscoveredTools = 4096

// Transport is the boundary between ARKEA's MCP client and a concrete
// transport. Implementations must honor context cancellation and must not
// reinterpret a remote response as trusted authority.
type Transport interface {
	Request(context.Context, string, any) (json.RawMessage, error)
	Notify(context.Context, string, any) error
	Close() error
}

// ToolDescriptor is remote, untrusted capability metadata. InputSchema is
// retained verbatim for inspection; it is not treated as an authorization grant.
type ToolDescriptor struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// ServerDescriptor records what a remote MCP server declared during discovery.
// ServerID is a local configured identifier, not a cryptographically verified identity.
type ServerDescriptor struct {
	ServerID     string                     `json:"server_id"`
	Name         string                     `json:"name"`
	Version      string                     `json:"version"`
	Protocol     string                     `json:"protocol_version"`
	Capabilities map[string]json.RawMessage `json:"capabilities"`
	Tools        []ToolDescriptor           `json:"tools"`
}

// ToolGrant is an explicit local permission to invoke one discovered tool.
type ToolGrant struct {
	ServerID string
	ToolName string
}

// ToolObservation is a normalized result from an external tool. Provenance
// identifies the configured endpoint and invocation, but does not authenticate
// the server or establish the semantic truth of its contents.
type ToolObservation struct {
	InvocationID string          `json:"invocation_id"`
	ServerID     string          `json:"server_id"`
	ServerName   string          `json:"server_name"`
	ToolName     string          `json:"tool_name"`
	Content      json.RawMessage `json:"content"`
	Structured   json.RawMessage `json:"structured_content,omitempty"`
	IsError      bool            `json:"is_error"`
}

// Client discovers remote MCP capabilities and invokes only explicitly
// granted tools. It has no PER reference and cannot commit entity transitions.
type Client struct {
	mu         sync.RWMutex
	servers    map[string]*clientServer
	grants     map[string]map[string]struct{}
	invocation atomic.Uint64
	closed     bool
}

type clientServer struct {
	transport  Transport
	descriptor ServerDescriptor
	mu         sync.Mutex
}

// NewClient creates an isolated MCP client registry.
func NewClient() *Client {
	return &Client{
		servers: make(map[string]*clientServer),
		grants:  make(map[string]map[string]struct{}),
	}
}

// RegisterServer performs MCP initialization and tools/list before making a
// server visible. Grants are exact tool names and are never inferred from
// descriptions or schemas. Registration fails closed on malformed discovery.
func (c *Client) RegisterServer(ctx context.Context, serverID string, transport Transport, grants []ToolGrant) (ServerDescriptor, error) {
	if c == nil || ctx == nil || transport == nil || strings.TrimSpace(serverID) == "" {
		return ServerDescriptor{}, fmt.Errorf("arkea MCP client: context, server ID and transport are required")
	}
	c.mu.RLock()
	closed := c.closed
	_, exists := c.servers[serverID]
	c.mu.RUnlock()
	if closed {
		return ServerDescriptor{}, fmt.Errorf("arkea MCP client: client is closed")
	}
	if exists {
		return ServerDescriptor{}, fmt.Errorf("arkea MCP client: server %q is already registered", serverID)
	}

	var initialized struct {
		ProtocolVersion string                     `json:"protocolVersion"`
		Capabilities    map[string]json.RawMessage `json:"capabilities"`
		ServerInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
	}
	raw, err := transport.Request(ctx, "initialize", map[string]any{
		"protocolVersion": ClientProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]string{"name": "arkea-internal-mcp", "version": "0.1.0"},
	})
	if err != nil {
		return ServerDescriptor{}, fmt.Errorf("arkea MCP client: initialize %q: %w", serverID, err)
	}
	if err := json.Unmarshal(raw, &initialized); err != nil {
		return ServerDescriptor{}, fmt.Errorf("arkea MCP client: invalid initialize response: %w", err)
	}
	if initialized.ProtocolVersion != ClientProtocolVersion ||
		strings.TrimSpace(initialized.ServerInfo.Name) == "" ||
		strings.TrimSpace(initialized.ServerInfo.Version) == "" ||
		initialized.Capabilities == nil {
		return ServerDescriptor{}, fmt.Errorf("arkea MCP client: server %q returned unsupported protocol or incomplete identity", serverID)
	}
	if err := transport.Notify(ctx, "notifications/initialized", map[string]any{}); err != nil {
		return ServerDescriptor{}, fmt.Errorf("arkea MCP client: initialized notification: %w", err)
	}

	var discoveredTools []ToolDescriptor
	if _, supportsTools := initialized.Capabilities["tools"]; supportsTools {
		cursor := ""
		seenCursors := make(map[string]struct{})
		for page := 0; page < maxToolListPages; page++ {
			params := map[string]any{}
			if cursor != "" {
				params["cursor"] = cursor
			}
			raw, err = transport.Request(ctx, "tools/list", params)
			if err != nil {
				return ServerDescriptor{}, fmt.Errorf("arkea MCP client: tools/list %q: %w", serverID, err)
			}
			var listed struct {
				Tools      []ToolDescriptor `json:"tools"`
				NextCursor string           `json:"nextCursor"`
			}
			if err := json.Unmarshal(raw, &listed); err != nil {
				return ServerDescriptor{}, fmt.Errorf("arkea MCP client: invalid tools/list response: %w", err)
			}
			discoveredTools = append(discoveredTools, listed.Tools...)
			if len(discoveredTools) > maxDiscoveredTools {
				return ServerDescriptor{}, fmt.Errorf("arkea MCP client: server %q exceeded the tool discovery limit", serverID)
			}
			if listed.NextCursor == "" {
				break
			}
			if _, duplicate := seenCursors[listed.NextCursor]; duplicate {
				return ServerDescriptor{}, fmt.Errorf("arkea MCP client: server %q repeated a tools/list cursor", serverID)
			}
			seenCursors[listed.NextCursor] = struct{}{}
			cursor = listed.NextCursor
			if page == maxToolListPages-1 {
				return ServerDescriptor{}, fmt.Errorf("arkea MCP client: server %q exceeded the tools/list page limit", serverID)
			}
		}
	}
	seen := make(map[string]struct{}, len(discoveredTools))
	for i := range discoveredTools {
		tool := &discoveredTools[i]
		if strings.TrimSpace(tool.Name) == "" || !json.Valid(tool.InputSchema) {
			return ServerDescriptor{}, fmt.Errorf("arkea MCP client: malformed tool descriptor at index %d", i)
		}
		var schema map[string]any
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil || schema["type"] != "object" {
			return ServerDescriptor{}, fmt.Errorf("arkea MCP client: tool %q must declare an object input schema", tool.Name)
		}
		if _, duplicate := seen[tool.Name]; duplicate {
			return ServerDescriptor{}, fmt.Errorf("arkea MCP client: duplicate tool %q", tool.Name)
		}
		seen[tool.Name] = struct{}{}
	}
	grantSet := make(map[string]struct{}, len(grants))
	for _, grant := range grants {
		if grant.ServerID != serverID || strings.TrimSpace(grant.ToolName) == "" {
			return ServerDescriptor{}, fmt.Errorf("arkea MCP client: grant must target server %q and a named tool", serverID)
		}
		if _, discovered := seen[grant.ToolName]; !discovered {
			return ServerDescriptor{}, fmt.Errorf("arkea MCP client: grant references undiscovered tool %q", grant.ToolName)
		}
		if _, duplicate := grantSet[grant.ToolName]; duplicate {
			return ServerDescriptor{}, fmt.Errorf("arkea MCP client: duplicate grant for tool %q", grant.ToolName)
		}
		grantSet[grant.ToolName] = struct{}{}
	}

	descriptor := ServerDescriptor{
		ServerID: serverID, Name: initialized.ServerInfo.Name,
		Version: initialized.ServerInfo.Version, Protocol: initialized.ProtocolVersion,
		Capabilities: initialized.Capabilities, Tools: discoveredTools,
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return ServerDescriptor{}, fmt.Errorf("arkea MCP client: client closed during server discovery")
	}
	if _, exists := c.servers[serverID]; exists {
		return ServerDescriptor{}, fmt.Errorf("arkea MCP client: server %q was registered concurrently", serverID)
	}
	c.servers[serverID] = &clientServer{transport: transport, descriptor: cloneServerDescriptor(descriptor)}
	c.grants[serverID] = grantSet
	return cloneServerDescriptor(descriptor), nil
}

// Servers returns a stable snapshot of discovered server descriptors.
func (c *Client) Servers() []ServerDescriptor {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	ids := make([]string, 0, len(c.servers))
	for id := range c.servers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	result := make([]ServerDescriptor, 0, len(ids))
	for _, id := range ids {
		result = append(result, cloneServerDescriptor(c.servers[id].descriptor))
	}
	return result
}

// CallTool invokes a discovered tool only when an exact local grant exists.
// The returned content is untrusted observation data, never PER authority.
func (c *Client) CallTool(ctx context.Context, serverID, toolName string, arguments json.RawMessage) (ToolObservation, error) {
	if c == nil || ctx == nil || strings.TrimSpace(serverID) == "" || strings.TrimSpace(toolName) == "" {
		return ToolObservation{}, fmt.Errorf("arkea MCP client: context, server and tool are required")
	}
	if err := ctx.Err(); err != nil {
		return ToolObservation{}, err
	}
	if len(arguments) == 0 || !json.Valid(arguments) {
		return ToolObservation{}, fmt.Errorf("arkea MCP client: tool arguments must be valid JSON")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(arguments, &object); err != nil || object == nil {
		return ToolObservation{}, fmt.Errorf("arkea MCP client: tool arguments must be a JSON object")
	}
	c.mu.RLock()
	server := c.servers[serverID]
	_, granted := c.grants[serverID][toolName]
	c.mu.RUnlock()
	if server == nil {
		return ToolObservation{}, fmt.Errorf("arkea MCP client: server %q is not registered", serverID)
	}
	if !granted {
		return ToolObservation{}, fmt.Errorf("arkea MCP client: invocation of %q on %q is not granted", toolName, serverID)
	}
	tool, ok := findTool(server.descriptor.Tools, toolName)
	if !ok {
		return ToolObservation{}, fmt.Errorf("arkea MCP client: tool %q is no longer in the discovered capability set", toolName)
	}
	if err := validateTopLevelArguments(tool.InputSchema, object); err != nil {
		return ToolObservation{}, fmt.Errorf("arkea MCP client: arguments for %q: %w", toolName, err)
	}
	server.mu.Lock()
	defer server.mu.Unlock()
	var result struct {
		Content           json.RawMessage `json:"content"`
		StructuredContent json.RawMessage `json:"structuredContent"`
		IsError           bool            `json:"isError"`
	}
	raw, err := server.transport.Request(ctx, "tools/call", map[string]any{
		"name": toolName, "arguments": object,
	})
	if err != nil {
		return ToolObservation{}, fmt.Errorf("arkea MCP client: call %q: %w", toolName, err)
	}
	if err := json.Unmarshal(raw, &result); err != nil || len(result.Content) == 0 {
		return ToolObservation{}, fmt.Errorf("arkea MCP client: malformed tool result")
	}
	var content []json.RawMessage
	if err := json.Unmarshal(result.Content, &content); err != nil || content == nil {
		return ToolObservation{}, fmt.Errorf("arkea MCP client: tool result content must be an array")
	}
	return ToolObservation{
		InvocationID: fmt.Sprintf("arkea-mcp-invocation:%d", c.invocation.Add(1)),
		ServerID:     serverID, ServerName: server.descriptor.Name, ToolName: toolName,
		Content:    append(json.RawMessage(nil), result.Content...),
		Structured: append(json.RawMessage(nil), result.StructuredContent...),
		IsError:    result.IsError,
	}, nil
}

// Close releases every registered transport. The registry becomes empty even
// when one or more transports report close errors.
func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	servers := c.servers
	c.servers = make(map[string]*clientServer)
	c.grants = make(map[string]map[string]struct{})
	c.mu.Unlock()
	var first error
	for _, server := range servers {
		server.mu.Lock()
		err := server.transport.Close()
		server.mu.Unlock()
		if err != nil && first == nil {
			first = err
		}
	}
	return first
}

func cloneServerDescriptor(value ServerDescriptor) ServerDescriptor {
	value.Capabilities = make(map[string]json.RawMessage, len(value.Capabilities))
	for key, raw := range value.Capabilities {
		value.Capabilities[key] = append(json.RawMessage(nil), raw...)
	}
	value.Tools = append([]ToolDescriptor(nil), value.Tools...)
	for i := range value.Tools {
		value.Tools[i].InputSchema = append(json.RawMessage(nil), value.Tools[i].InputSchema...)
	}
	return value
}

func findTool(tools []ToolDescriptor, name string) (ToolDescriptor, bool) {
	for _, tool := range tools {
		if tool.Name == name {
			return tool, true
		}
	}
	return ToolDescriptor{}, false
}

// validateTopLevelArguments enforces the common top-level JSON Schema contract
// (required, properties/type, and additionalProperties=false). Nested schema
// constraints remain the remote server's responsibility and never grant access.
func validateTopLevelArguments(rawSchema json.RawMessage, arguments map[string]json.RawMessage) error {
	var schema struct {
		Properties map[string]struct {
			Type string `json:"type"`
		} `json:"properties"`
		Required             []string `json:"required"`
		AdditionalProperties *bool    `json:"additionalProperties"`
	}
	if err := json.Unmarshal(rawSchema, &schema); err != nil {
		return fmt.Errorf("invalid discovered input schema")
	}
	for _, name := range schema.Required {
		if _, ok := arguments[name]; !ok {
			return fmt.Errorf("required argument %q is missing", name)
		}
	}
	if schema.AdditionalProperties != nil && !*schema.AdditionalProperties {
		for name := range arguments {
			if _, ok := schema.Properties[name]; !ok {
				return fmt.Errorf("argument %q is not declared by the tool schema", name)
			}
		}
	}
	for name, raw := range arguments {
		property, declared := schema.Properties[name]
		if !declared || property.Type == "" {
			continue
		}
		var value any
		decoder := json.NewDecoder(strings.NewReader(string(raw)))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			return fmt.Errorf("argument %q is invalid JSON", name)
		}
		valid := false
		switch property.Type {
		case "string":
			_, valid = value.(string)
		case "boolean":
			_, valid = value.(bool)
		case "object":
			_, valid = value.(map[string]any)
		case "array":
			_, valid = value.([]any)
		case "number":
			_, valid = value.(json.Number)
		case "integer":
			if number, ok := value.(json.Number); ok {
				if parsed, err := number.Float64(); err == nil {
					valid = math.Trunc(parsed) == parsed
				}
			}
		case "null":
			valid = value == nil
		default:
			return fmt.Errorf("argument %q uses unsupported schema type %q", name, property.Type)
		}
		if !valid {
			return fmt.Errorf("argument %q must have type %q", name, property.Type)
		}
	}
	return nil
}
