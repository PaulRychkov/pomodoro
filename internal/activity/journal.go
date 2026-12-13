package activity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

func ImportJournal(ctx context.Context, path string, store SegmentStore) (int, error) {
	if path == "" {
		return 0, nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read the journal of segments: %w", err)
	}
	var segs []models.ActivitySegment
	if err := json.Unmarshal(raw, &segs); err != nil {
		return 0, errors.Join(fmt.Errorf("parse the journal of segments: %w", err), os.Rename(path, path+".bad"))
	}
	for i := range segs {
		if segs[i].CreatedAt.IsZero() {
			segs[i].CreatedAt = segs[i].StartedAt
		}
		if err := store.SaveSegment(ctx, &segs[i]); err != nil {
			return i, err
		}
	}
	return len(segs), os.Rename(path, path+".imported")
}
