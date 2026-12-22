package mcp

import (
	"context"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

func (t *tools) addWrites(srv *mcp.Server) {
	no := false
	add(t, srv, &mcp.Tool{Name: "update_hike", Title: "Change a hike",
		Description: "Changes a hike's name, notes or labels; what is left out stays. It answers with the hike before and after.",
		Annotations: &mcp.ToolAnnotations{IdempotentHint: true, OpenWorldHint: &no}}, t.updateHike)
}

type updateIn struct {
	ID     string    `json:"id" jsonschema:"one of list_hikes'"`
	Name   *string   `json:"name,omitempty" jsonschema:"200 characters at most"`
	Notes  *string   `json:"notes,omitempty" jsonschema:"replaces the notes, 10000 characters at most; empty for none"`
	Labels *[]string `json:"labels,omitempty" jsonschema:"replaces the labels: give those to keep too; 20 at most, 32 characters each"`
}

type change struct {
	Was detail `json:"was"`
	Now detail `json:"now"`
}

func (t *tools) updateHike(ctx context.Context, me uuid.UUID, in updateIn) (change, error) {
	if in.Name == nil && in.Notes == nil && in.Labels == nil {
		return change{}, inputError("give a name, notes or labels to change")
	}
	old, err := t.own(ctx, me, in.ID)
	if err != nil {
		return change{}, err
	}
	was := detailOf(old)
	h, err := t.Hikes.Update(ctx, me, old.ID, domain.HikeUpdate{Name: in.Name, Notes: in.Notes, Labels: in.Labels})
	if err != nil {
		return change{}, err
	}
	return change{Was: was, Now: detailOf(h)}, nil
}
