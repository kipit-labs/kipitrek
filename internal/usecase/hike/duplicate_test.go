package hike

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/kipit-labs/kipitrek/internal/domain"
)

func TestImportDuplicate(t *testing.T) {
	ctx := context.Background()
	repo := &fakeRepo{duplicate: &domain.Hike{ID: uuid.New(), Name: "Lac Blanc"}}
	svc := NewService(repo, fakeParser{res: &domain.ParsedTrack{Segments: twoPoints}}, ownerOnly{})
	for name, imp := range map[string]func(context.Context, uuid.UUID, string, []byte) (*domain.Hike, error){"done": svc.Import, "planned": svc.ImportPlanned} {
		var duplicate *domain.DuplicateError
		if _, err := imp(ctx, uuid.New(), "a.gpx", nil); !errors.As(err, &duplicate) || duplicate.Hike != repo.duplicate {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if len(repo.hikes) != 0 {
		t.Errorf("stored %d duplicates", len(repo.hikes))
	}
	for _, planned := range []bool{false, true} {
		if h, err := svc.ImportAnyway(ctx, uuid.New(), "a.gpx", nil, planned); err != nil || h.Planned != planned {
			t.Errorf("anyway, planned %t: %+v, %v", planned, h, err)
		}
	}
	if len(repo.hikes) != 2 {
		t.Errorf("stored %d hikes anyway", len(repo.hikes))
	}
}
