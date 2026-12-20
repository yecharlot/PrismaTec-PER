package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/yecharlot/PrismaTec-PER/arkea"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// RecursiveDecompositionPlanner is trusted local wiring. It must resolve the
// intellectual graph and PER snapshot locally; MCP callers cannot choose either.
type RecursiveDecompositionPlanner interface {
	PlanRecursiveDecomposition(context.Context, arkea.IntellectualNeed, arkea.GraphRecursiveDecompositionOptions) (arkea.GraphRecursiveDecompositionPlan, error)
}

// PERRecursiveDecompositionPlanner plans against one committed PER-owned graph.
// It is read-only: it never persists proposals or changes the entity.
type PERRecursiveDecompositionPlanner struct {
	graph  *arkea.PERIntellectualGraph
	entity *per.Entity
}

func NewPERRecursiveDecompositionPlanner(graph *arkea.PERIntellectualGraph, entity *per.Entity) (*PERRecursiveDecompositionPlanner, error) {
	if graph == nil || entity == nil || strings.TrimSpace(string(entity.Identity().RootCID)) == "" {
		return nil, fmt.Errorf("arkea MCP: PER recursive planner requires graph store and entity")
	}
	return &PERRecursiveDecompositionPlanner{graph: graph, entity: entity}, nil
}

func (p *PERRecursiveDecompositionPlanner) PlanRecursiveDecomposition(ctx context.Context, need arkea.IntellectualNeed, options arkea.GraphRecursiveDecompositionOptions) (arkea.GraphRecursiveDecompositionPlan, error) {
	if p == nil || p.graph == nil || p.entity == nil {
		return arkea.GraphRecursiveDecompositionPlan{}, fmt.Errorf("arkea MCP: PER recursive planner is not initialized")
	}
	if ctx == nil {
		return arkea.GraphRecursiveDecompositionPlan{}, fmt.Errorf("arkea MCP: context is required")
	}
	identity := p.entity.Identity()
	snapshot := p.entity.Snapshot()
	graph, err := p.graph.Load(ctx)
	if err != nil {
		return arkea.GraphRecursiveDecompositionPlan{}, err
	}
	if graph.RootCID != identity.RootCID {
		return arkea.GraphRecursiveDecompositionPlan{}, fmt.Errorf("arkea MCP: intellectual graph owner does not match PER entity identity")
	}
	return arkea.PlanGraphRecursiveDecompositions(ctx, graph, need, identity.RootCID, snapshot.Version, options)
}
