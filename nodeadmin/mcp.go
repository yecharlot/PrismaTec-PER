package nodeadmin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type MCPServer interface {
	Serve(context.Context, io.Reader, io.Writer) error
}

type mcpEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

func (s *Server) dispatchMCP(ctx context.Context, body []byte, base MCPServer) ([]byte, bool, error) {
	var req mcpEnvelope
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, false, fmt.Errorf("invalid MCP JSON-RPC: %w", err)
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		return nil, false, fmt.Errorf("invalid MCP JSON-RPC envelope")
	}
	if len(req.ID) == 0 {
		return nil, true, nil
	}
	if req.Method == "tools/list" {
		raw, err := callBaseMCP(ctx, base, body)
		if err != nil {
			return nil, false, err
		}
		var envelope struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Result  struct {
				Tools []map[string]any `json:"tools"`
			} `json:"result"`
			Error any `json:"error"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return nil, false, err
		}
		if envelope.Error != nil {
			return raw, false, nil
		}
		envelope.Result.Tools = append(envelope.Result.Tools, s.nodeToolDefinitions()...)
		out, err := json.Marshal(envelope)
		return out, false, err
	}
	if req.Method != "tools/call" {
		raw, err := callBaseMCP(ctx, base, body)
		return raw, false, err
	}

	var call struct {
		Name      string                     `json:"name"`
		Arguments map[string]json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &call); err != nil {
		return nil, false, fmt.Errorf("invalid MCP tool call")
	}
	if !strings.HasPrefix(call.Name, "per.") {
		raw, err := callBaseMCP(ctx, base, body)
		return raw, false, err
	}

	value, err := s.callNodeTool(ctx, call.Name, call.Arguments)
	result := map[string]any{
		"content": []map[string]string{{"type": "text", "text": ""}},
	}
	if err != nil {
		result["isError"] = true
		result["content"] = []map[string]string{{"type": "text", "text": err.Error()}}
	} else {
		encoded, encodeErr := json.Marshal(value)
		if encodeErr != nil {
			return nil, false, encodeErr
		}
		result["content"] = []map[string]string{{"type": "text", "text": string(encoded)}}
	}
	out, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      json.RawMessage(req.ID),
		"result":  result,
	})
	return out, false, err
}

func callBaseMCP(ctx context.Context, base MCPServer, body []byte) ([]byte, error) {
	if base == nil {
		return nil, fmt.Errorf("ARKEA MCP server is not configured")
	}
	var out bytes.Buffer
	message := append(append([]byte(nil), body...), '\n')
	if err := base.Serve(ctx, bytes.NewReader(message), &out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (s *Server) nodeToolDefinitions() []map[string]any {
	object := func(properties map[string]any) map[string]any {
		return map[string]any{
			"type":                 "object",
			"properties":           properties,
			"additionalProperties": false,
		}
	}
	return []map[string]any{
		{
			"name":        "per.data.list",
			"description": "List pinned content blocks in the active datastore. Every CID is verified. The result includes storage_scope because Cloudflare-backed namespaces may be shared across nodes.",
			"inputSchema": object(map[string]any{}),
		},
		{
			"name":        "per.data.put",
			"description": "Store and pin a content block in the configured datastore from base64 bytes. Returns its CIDv1/raw/SHA-256 identifier. Maximum decoded size is 4 MiB.",
			"inputSchema": object(map[string]any{"content_base64": map[string]any{"type": "string", "maxLength": base64.StdEncoding.EncodedLen(maxAdminBlockBytes)}}),
		},
		{
			"name":        "per.data.get",
			"description": "Retrieve a block from the configured datastore by CID after content verification. Returns base64 content and privacy metadata.",
			"inputSchema": object(map[string]any{"cid": map[string]any{"type": "string"}}),
		},
		{
			"name":        "per.data.providers",
			"description": "Query public IPFS Amino DHT for a CID and report provider records, reachable peers, and peers that negotiated the exact native Bitswap protocol. This is a live observation, not a custody guarantee.",
			"inputSchema": object(map[string]any{"cid": map[string]any{"type": "string"}}),
		},
		{
			"name":        "per.data.retrieve",
			"description": "Retrieve a public raw CIDv1 block from discovered providers over native Bitswap, verify its CID, then pin it in this node's configured datastore. Private blocks are never fetched through public IPFS.",
			"inputSchema": object(map[string]any{"cid": map[string]any{"type": "string"}}),
		},
		{
			"name":        "per.data.retrieve_from_peer",
			"description": "Retrieve a public CID block from one exact connected or address-known PER PeerID over the native PER block-exchange protocol. The block is CID-verified and pinned locally; this bypasses public Amino DHT provider discovery.",
			"inputSchema": object(map[string]any{
				"cid":     map[string]any{"type": "string"},
				"peer_id": map[string]any{"type": "string"},
			}),
		},
		{
			"name":        "per.entity.inspect",
			"description": "Inspect the locally persisted manifest for a stable RootCID. Reports version, head commit CID and evidence hash; it does not claim remote custody.",
			"inputSchema": object(map[string]any{"root_cid": map[string]any{"type": "string"}}),
		},
		{
			"name":        "per.arkea.graph.inspect",
			"description": "Inspect the verified, locally persisted ARKEA intellectual graph for one RootCID. Read-only: reports objects, relations, derivations and computational model topology; it does not commit PER transitions or fetch remote data.",
			"inputSchema": object(map[string]any{"root_cid": map[string]any{"type": "string"}}),
		},
		{
			"name":        "per.arkea.execution.preview_step",
			"description": "Preview exactly one deterministic neuron step from a locally persisted, verified PER execution checkpoint. Read-only: returns the next checkpoint and step result but never commits or mutates the entity.",
			"inputSchema": object(map[string]any{
				"root_cid":     map[string]any{"type": "string"},
				"execution_id": map[string]any{"type": "string"},
			}),
		},
		{
			"name":        "per.arkea.execution.preview_step",
			"description": "Preview one deterministic neuron step from a verified local PER execution checkpoint. Read-only: returns the next checkpoint and step result without persisting or mutating the entity.",
			"inputSchema": object(map[string]any{
				"root_cid":     map[string]any{"type": "string"},
				"execution_id": map[string]any{"type": "string"},
			}),
		},
		{
			"name":        "per.entity.provide",
			"description": "Publish a locally persisted entity manifest and announce its complete immutable commit DAG to the PER/IPFS provider network.",
			"inputSchema": object(map[string]any{"root_cid": map[string]any{"type": "string"}}),
		},
		{
			"name":        "per.entity.sync",
			"description": "Recover a complete entity DAG for a RootCID from an explicitly authorized custodian. Validates signatures, CID integrity, causal chain, outbox, cognition and AOS dependencies before atomic installation.",
			"inputSchema": object(map[string]any{"root_cid": map[string]any{"type": "string"}}),
		},
		{
			"name":        "per.ans.resolve",
			"description": "Resolve a signed ANS name in this node's configured local PER network. Does not perform global discovery or serve the application.",
			"inputSchema": object(map[string]any{"name": map[string]any{"type": "string"}}),
		},
		{
			"name":        "per.ans.global.resolve",
			"description": "Resolve a globally signed ANS record using the PER-specific Kademlia network. Requires configured PER_ANS_BOOTSTRAP_PEERS; this does not serve the application.",
			"inputSchema": object(map[string]any{"name": map[string]any{"type": "string"}}),
		},
		{
			"name":        "per.ans.global.publish",
			"description": "Publish an owner-signed global ANS record to the PER-specific Kademlia network. The node never receives a private key.",
			"inputSchema": object(map[string]any{"record": map[string]any{"type": "object"}}),
		},
		{
			"name":        "per.ans.register",
			"description": "Register an owner-signed ANS record in this node's local network namespace. The caller supplies the signature; the node never receives a private key.",
			"inputSchema": object(map[string]any{"record": map[string]any{"type": "object"}}),
		},
		{
			"name":        "per.node.status",
			"description": "Read PER node identity, addresses, peers, DHT routing size and storage configuration.",
			"inputSchema": object(map[string]any{}),
		},
		{
			"name":        "per.node.peers",
			"description": "List currently connected libp2p peers and their known addresses.",
			"inputSchema": object(map[string]any{}),
		},
		{
			"name":        "per.node.connect_peer",
			"description": "Connect to a peer using a full libp2p multiaddress ending in /p2p/<peer-id>.",
			"inputSchema": object(map[string]any{"address": map[string]any{"type": "string"}}),
		},
		{
			"name":        "per.node.disconnect_peer",
			"description": "Disconnect one connected peer without changing entity identity, custody or state.",
			"inputSchema": object(map[string]any{"peer_id": map[string]any{"type": "string"}}),
		},
		{
			"name":        "per.lispai.evaluate",
			"description": "Evaluate bounded LispAI using its pure evaluator. Returns uncommitted state proposals only.",
			"inputSchema": object(map[string]any{"source": map[string]any{"type": "string"}}),
		},
		{
			"name":        "per.lispai.state",
			"description": "Read the persistent node-control PER entity state, RootCID, version and causal history length.",
			"inputSchema": object(map[string]any{}),
		},
		{
			"name":        "per.lispai.commit",
			"description": "Evaluate LispAI against the current control-entity snapshot and commit its typed state proposals through RequestTransition. Requires the exact expected version.",
			"inputSchema": object(map[string]any{
				"source":           map[string]any{"type": "string"},
				"expected_version": map[string]any{"type": "integer"},
				"transition_id":    map[string]any{"type": "string"},
			}),
		},
		{
			"name":        "per.lispai.stage",
			"description": "Evaluate LispAI and store a pinned immutable source/evaluation artifact by CID. It is not activated and changes no PER entity.",
			"inputSchema": object(map[string]any{"source": map[string]any{"type": "string"}}),
		},
		{
			"name":        "per.aos.activate",
			"description": "Compile LISPAI-AOS and commit its version-bound definition through RequestTransition. Requires the exact expected version.",
			"inputSchema": object(map[string]any{
				"source":           map[string]any{"type": "string"},
				"expected_version": map[string]any{"type": "integer"},
				"transition_id":    map[string]any{"type": "string"},
			}),
		},
		{
			"name":        "per.aos.active",
			"description": "Read the currently committed AOS definition block from the PER content store.",
			"inputSchema": object(map[string]any{}),
		},
		{
			"name":        "per.aos.stage",
			"description": "Compile LISPAI-AOS for an explicit RootCID and store a pinned immutable candidate manifest. Staging is not entity activation or a committed transition.",
			"inputSchema": object(map[string]any{
				"source":   map[string]any{"type": "string"},
				"root_cid": map[string]any{"type": "string"},
			}),
		},
	}
}

func (s *Server) callNodeTool(ctx context.Context, name string, args map[string]json.RawMessage) (any, error) {
	switch name {
	case "per.data.list":
		cids, err := s.cfg.Store.ListPinnedBlocks(ctx)
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0, len(cids))
		for _, contentCID := range cids {
			block, err := s.cfg.Store.GetBlock(ctx, contentCID)
			if err != nil {
				return nil, err
			}
			private, err := s.cfg.Store.IsPrivateBlock(ctx, contentCID)
			if err != nil {
				return nil, err
			}
			items = append(items, map[string]any{"cid": contentCID, "bytes": len(block), "pinned": true, "private": private})
		}
		return map[string]any{"blocks": items, "count": len(items), "storage_scope": s.blockStorageScope()}, nil
	case "per.data.put":
		var encoded string
		if err := json.Unmarshal(args["content_base64"], &encoded); err != nil {
			return nil, fmt.Errorf("content_base64 is required")
		}
		if len(encoded) > base64.StdEncoding.EncodedLen(maxAdminBlockBytes) {
			return nil, fmt.Errorf("content exceeds 4 MiB limit")
		}
		content, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("content_base64 is invalid")
		}
		if len(content) == 0 {
			return nil, fmt.Errorf("empty blocks are not accepted")
		}
		contentCID, err := s.cfg.Store.PutBlock(ctx, content)
		if err != nil {
			return nil, err
		}
		return map[string]any{"cid": contentCID, "bytes": len(content), "pinned": true, "storage_scope": s.blockStorageScope()}, nil
	case "per.data.get":
		var contentCID string
		if err := json.Unmarshal(args["cid"], &contentCID); err != nil || strings.TrimSpace(contentCID) == "" {
			return nil, fmt.Errorf("cid is required")
		}
		block, err := s.cfg.Store.GetBlock(ctx, contentCID)
		if err != nil {
			return nil, err
		}
		if len(block) > maxAdminBlockBytes {
			return nil, fmt.Errorf("block exceeds 4 MiB MCP response limit")
		}
		private, err := s.cfg.Store.IsPrivateBlock(ctx, contentCID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"cid": contentCID, "bytes": len(block), "private": private, "storage_scope": s.blockStorageScope(), "content_base64": base64.StdEncoding.EncodeToString(block)}, nil
	case "per.data.providers":
		var contentCID string
		if err := json.Unmarshal(args["cid"], &contentCID); err != nil || strings.TrimSpace(contentCID) == "" {
			return nil, fmt.Errorf("cid is required")
		}
		capabilities, err := s.probePublicCID(ctx, contentCID)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"cid":                          contentCID,
			"provider_record_count":        capabilities.IPFSProviderRecords,
			"provider_records":             s.providerPeerDetails(capabilities.ProviderRecordPeers),
			"reachable_provider_count":     capabilities.ReachableProviders,
			"reachable_providers":          s.providerPeerDetails(capabilities.ReachableProviderPeers),
			"bitswap_compatible_providers": s.providerPeerDetails(capabilities.BitswapProviders),
			"per_exchange_providers":       s.providerPeerDetails(capabilities.PERProviders),
			"private_per_providers":        s.providerPeerDetails(capabilities.PrivatePERProviders),
			"global_discovery":             capabilities.GlobalDiscovery,
			"global_exchange":              capabilities.GlobalExchange,
			"observed_at":                  capabilities.ObservedAt,
			"expires_at":                   capabilities.ExpiresAt,
		}, nil
	case "per.data.retrieve":
		var contentCID string
		if err := json.Unmarshal(args["cid"], &contentCID); err != nil || strings.TrimSpace(contentCID) == "" {
			return nil, fmt.Errorf("cid is required")
		}
		return s.retrievePublicBlock(ctx, contentCID)
	case "per.data.retrieve_from_peer":
		var contentCID, peerID string
		if err := json.Unmarshal(args["cid"], &contentCID); err != nil || strings.TrimSpace(contentCID) == "" {
			return nil, fmt.Errorf("cid is required")
		}
		if err := json.Unmarshal(args["peer_id"], &peerID); err != nil || strings.TrimSpace(peerID) == "" {
			return nil, fmt.Errorf("peer_id is required")
		}
		return s.retrieveBlockFromPeer(ctx, contentCID, peerID)
	case "per.arkea.graph.inspect":
		var rootCID string
		if err := json.Unmarshal(args["root_cid"], &rootCID); err != nil || strings.TrimSpace(rootCID) == "" {
			return nil, fmt.Errorf("root_cid is required")
		}
		return s.inspectARKEAGraph(ctx, rootCID)
	case "per.arkea.execution.preview_step":
		var rootCID, executionID string
		if err := json.Unmarshal(args["root_cid"], &rootCID); err != nil || strings.TrimSpace(rootCID) == "" {
			return nil, fmt.Errorf("root_cid is required")
		}
		if err := json.Unmarshal(args["execution_id"], &executionID); err != nil || strings.TrimSpace(executionID) == "" {
			return nil, fmt.Errorf("execution_id is required")
		}
		return s.previewComputationalStep(ctx, rootCID, executionID, nil)
	case "per.arkea.execution.preview_step":
		var rootCID, executionID string
		if err := json.Unmarshal(args["root_cid"], &rootCID); err != nil || strings.TrimSpace(rootCID) == "" {
			return nil, fmt.Errorf("root_cid is required")
		}
		if err := json.Unmarshal(args["execution_id"], &executionID); err != nil || strings.TrimSpace(executionID) == "" {
			return nil, fmt.Errorf("execution_id is required")
		}
		return s.previewComputationalStep(ctx, rootCID, executionID, nil)
	case "per.entity.inspect":
		root, err := entityRootArgument(args)
		if err != nil {
			return nil, err
		}
		manifest, err := s.cfg.Store.EntityManifest(ctx, root)
		if err != nil {
			return nil, err
		}
		return entityManifestResponse(manifest, s.blockStorageScope(), "local"), nil
	case "per.entity.provide":
		root, err := entityRootArgument(args)
		if err != nil {
			return nil, err
		}
		if s.cfg.EntitySync == nil {
			return nil, fmt.Errorf("entity synchronization is not configured")
		}
		if err := s.cfg.EntitySync.ProvideEntity(ctx, root); err != nil {
			return nil, err
		}
		manifest, err := s.cfg.Store.EntityManifest(ctx, root)
		if err != nil {
			return nil, err
		}
		result := entityManifestResponse(manifest, s.blockStorageScope(), "published")
		result["published"] = true
		if s.cfg.Host != nil {
			result["provider_peer_id"] = s.cfg.Host.ID().String()
		}
		return result, nil
	case "per.entity.sync":
		root, err := entityRootArgument(args)
		if err != nil {
			return nil, err
		}
		if s.cfg.EntitySync == nil {
			return nil, fmt.Errorf("entity synchronization is not configured")
		}
		manifest, err := s.cfg.EntitySync.SyncEntity(ctx, root)
		if err != nil {
			return nil, err
		}
		result := entityManifestResponse(manifest, s.blockStorageScope(), "recovered")
		result["recovered"] = true
		result["atomic_install"] = true
		return result, nil
	case "per.ans.resolve":
		var name string
		if err := json.Unmarshal(args["name"], &name); err != nil || strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("name is required")
		}
		if s.cfg.ANSRegistry == nil || strings.TrimSpace(s.cfg.ANSNetworkID) == "" {
			return nil, fmt.Errorf("ANS registry is not configured")
		}
		return s.cfg.ANSRegistry.Resolve(ctx, "local", s.cfg.ANSNetworkID, name)
	case "per.ans.global.resolve":
		var name string
		if err := json.Unmarshal(args["name"], &name); err != nil || strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("name is required")
		}
		if s.cfg.ANSGlobal == nil {
			return nil, fmt.Errorf("global ANS routing is not configured; set PER_ANS_BOOTSTRAP_PEERS")
		}
		return s.cfg.ANSGlobal.Resolve(ctx, name)
	case "per.ans.global.publish":
		var record per.ANSRecord
		if err := json.Unmarshal(args["record"], &record); err != nil {
			return nil, fmt.Errorf("record must be a signed global ANS record object")
		}
		if s.cfg.ANSGlobal == nil {
			return nil, fmt.Errorf("global ANS routing is not configured; set PER_ANS_BOOTSTRAP_PEERS")
		}
		if err := s.cfg.ANSGlobal.Publish(ctx, record); err != nil {
			return nil, err
		}
		return map[string]any{"published": true, "scope": record.Scope, "name": record.Name, "root_cid": record.RootCID, "version": record.Version}, nil
	case "per.ans.register":
		var record per.ANSRecord
		if err := json.Unmarshal(args["record"], &record); err != nil {
			return nil, fmt.Errorf("record must be a signed ANS record object")
		}
		if s.cfg.ANSRegistry == nil || strings.TrimSpace(s.cfg.ANSNetworkID) == "" {
			return nil, fmt.Errorf("ANS registry is not configured")
		}
		if record.Scope != per.ANSScopeLocal || record.NetworkID != s.cfg.ANSNetworkID {
			return nil, fmt.Errorf("only this node's configured local ANS network is accepted")
		}
		if err := s.cfg.ANSRegistry.Register(ctx, record); err != nil {
			return nil, err
		}
		return map[string]any{"registered": true, "scope": record.Scope, "network_id": record.NetworkID, "name": record.Name, "root_cid": record.RootCID, "version": record.Version}, nil
	case "per.node.status":
		return s.status(), nil
	case "per.node.peers":
		return map[string]any{"peers": s.peerList()}, nil
	case "per.node.connect_peer":
		var address string
		if err := json.Unmarshal(args["address"], &address); err != nil {
			return nil, fmt.Errorf("address is required")
		}
		connectCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		connected, err := s.connectPeer(connectCtx, address)
		if err != nil {
			return nil, err
		}
		return map[string]any{"connected": connected}, nil
	case "per.node.disconnect_peer":
		var peerID string
		if err := json.Unmarshal(args["peer_id"], &peerID); err != nil {
			return nil, fmt.Errorf("peer_id is required")
		}
		disconnected, err := s.disconnectPeer(peerID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"disconnected": disconnected}, nil
	case "per.lispai.state":
		snapshot := s.cfg.Entity.Snapshot()
		return map[string]any{
			"root_cid":       string(s.cfg.Entity.Identity().RootCID),
			"version":        snapshot.Version,
			"state":          snapshot.Data(),
			"history_length": len(s.cfg.Entity.History()),
		}, nil
	case "per.lispai.commit":
		var source, transitionID string
		var expectedVersion *uint64
		if err := json.Unmarshal(args["source"], &source); err != nil {
			return nil, fmt.Errorf("source is required")
		}
		if len(args["expected_version"]) == 0 || json.Unmarshal(args["expected_version"], &expectedVersion) != nil || expectedVersion == nil {
			return nil, fmt.Errorf("expected_version is required")
		}
		if len(args["transition_id"]) > 0 {
			if err := json.Unmarshal(args["transition_id"], &transitionID); err != nil {
				return nil, fmt.Errorf("transition_id must be a string")
			}
		}
		return s.commitLisp(ctx, source, *expectedVersion, transitionID)
	case "per.lispai.evaluate", "per.lispai.stage":
		var source string
		if err := json.Unmarshal(args["source"], &source); err != nil {
			return nil, fmt.Errorf("source is required")
		}
		if name == "per.lispai.evaluate" {
			snapshot := s.cfg.Entity.Snapshot()
			result, err := evaluateLispWithMemory(ctx, source, snapshot.Data())
			if err != nil {
				return nil, err
			}
			return map[string]any{"mode": "dry_run", "result": result, "expected_version": snapshot.Version, "committed": false}, nil
		}
		return s.stageLisp(ctx, source)
	case "per.aos.activate":
		var source, transitionID string
		var expectedVersion *uint64
		if err := json.Unmarshal(args["source"], &source); err != nil {
			return nil, fmt.Errorf("source is required")
		}
		if len(args["expected_version"]) == 0 || json.Unmarshal(args["expected_version"], &expectedVersion) != nil || expectedVersion == nil {
			return nil, fmt.Errorf("expected_version is required")
		}
		if len(args["transition_id"]) > 0 {
			if err := json.Unmarshal(args["transition_id"], &transitionID); err != nil {
				return nil, fmt.Errorf("transition_id must be a string")
			}
		}
		return s.activateAOS(ctx, source, *expectedVersion, transitionID)
	case "per.aos.active":
		cid := s.cfg.Entity.AOSDefinitionCID()
		if cid == "" {
			return map[string]any{"active": false}, nil
		}
		block, err := s.cfg.Store.GetAOSDefinitionBlock(ctx, cid)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"active": true, "definition_cid": cid,
			"effective_entity_version": block.EffectiveEntityVersion,
			"manifest":                 block.Manifest,
		}, nil
	case "per.aos.stage":
		var source, root string
		if err := json.Unmarshal(args["source"], &source); err != nil {
			return nil, fmt.Errorf("source is required")
		}
		if err := json.Unmarshal(args["root_cid"], &root); err != nil {
			return nil, fmt.Errorf("root_cid is required")
		}
		return s.stageAOS(ctx, source, root)
	default:
		return nil, fmt.Errorf("unknown PER MCP tool %q", name)
	}
}
