package activity

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

const (
	spoolSendTimeout = 3 * time.Second
	spoolRetryEvery  = 15 * time.Second
)

type spooled struct {
	seg      models.ActivitySegment
	revision int
}

type Spool struct {
	path string
	log  *zap.Logger

	mu       sync.Mutex
	store    SegmentStore
	pending  []spooled
	revision int
}

func NewSpool(path string, log *zap.Logger) *Spool {
	if log == nil {
		log = zap.NewNop()
	}
	s := &Spool{path: path, log: log}
	if path == "" {
		return s
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Warn("журнал отрезков активности не читается", zap.Error(err))
		}
		return s
	}
	var segs []models.ActivitySegment
	if err := json.Unmarshal(raw, &segs); err != nil {
		log.Error("журнал отрезков активности повреждён, отложен", zap.Error(err))
		_ = os.Rename(path, path+".bad")
		return s
	}
	for _, seg := range segs {
		s.pending = append(s.pending, spooled{seg: seg})
	}
	if len(segs) > 0 {
		log.Info("отрезки активности ждут записи в базу", zap.Int("count", len(segs)))
	}
	return s
}

func (s *Spool) Attach(store SegmentStore) {
	s.mu.Lock()
	s.store = store
	s.mu.Unlock()
}

func (s *Spool) Pending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.pending)
}

func (s *Spool) Run(ctx context.Context) {
	ticker := time.NewTicker(spoolRetryEvery)
	defer ticker.Stop()
	for {
		s.Flush(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Spool) SaveSegment(ctx context.Context, seg *models.ActivitySegment) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store != nil && len(s.pending) == 0 {
		err := send(ctx, s.store, seg)
		if err == nil {
			return nil
		}
		s.log.Warn("база недоступна, отрезки активности копятся на диске", zap.Error(err))
	}
	s.keepLocked(*seg)
	return s.persistLocked()
}

func (s *Spool) Flush(ctx context.Context) {
	delivered := 0
	defer func() {
		if delivered == 0 {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.persistLocked(); err != nil {
			s.log.Warn("журнал отрезков активности не сохранён", zap.Error(err))
		}
		s.log.Info("отложенные отрезки активности записаны в базу", zap.Int("count", delivered), zap.Int("left", len(s.pending)))
	}()
	for {
		item, store, ok := s.next()
		if !ok {
			return
		}
		if err := send(ctx, store, &item.seg); err != nil {
			if !alive(ctx, store) {
				return
			}
			if err = send(ctx, store, &item.seg); err != nil {
				s.log.Error("база не приняла отрезок активности", zap.Error(err), zap.Time("с", item.seg.StartedAt), zap.String("тип", item.seg.Kind))
			}
		}
		s.settle(item)
		delivered++
	}
}

func (s *Spool) next() (spooled, SegmentStore, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil || len(s.pending) == 0 {
		return spooled{}, nil, false
	}
	return s.pending[0], s.store, true
}

func (s *Spool) settle(item spooled) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.pending {
		if s.pending[i].seg.ID == item.seg.ID && s.pending[i].revision == item.revision {
			s.pending = append(s.pending[:i:i], s.pending[i+1:]...)
			return
		}
	}
}

func (s *Spool) keepLocked(seg models.ActivitySegment) {
	s.revision++
	for i := range s.pending {
		if s.pending[i].seg.ID == seg.ID {
			s.pending[i] = spooled{seg: seg, revision: s.revision}
			return
		}
	}
	s.pending = append(s.pending, spooled{seg: seg, revision: s.revision})
}

func (s *Spool) persistLocked() error {
	if s.path == "" {
		return nil
	}
	if len(s.pending) == 0 {
		if err := os.Remove(s.path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove activity spool: %w", err)
		}
		return nil
	}
	segs := make([]models.ActivitySegment, 0, len(s.pending))
	for _, p := range s.pending {
		segs = append(segs, p.seg)
	}
	return writeJSONFile(s.path, segs)
}

func (s *Spool) ListSegments(ctx context.Context, from, to time.Time) ([]models.ActivitySegment, error) {
	return s.list(func(store SegmentStore) ([]models.ActivitySegment, error) {
		return store.ListSegments(ctx, from, to)
	}, func(seg models.ActivitySegment) bool {
		return seg.StartedAt.Before(to) && seg.EndedAt.After(from)
	})
}

func (s *Spool) ListSessionSegments(ctx context.Context, sessionID uuid.UUID) ([]models.ActivitySegment, error) {
	return s.list(func(store SegmentStore) ([]models.ActivitySegment, error) {
		return store.ListSessionSegments(ctx, sessionID)
	}, func(seg models.ActivitySegment) bool {
		return seg.SessionID != nil && *seg.SessionID == sessionID
	})
}

func (s *Spool) list(stored func(SegmentStore) ([]models.ActivitySegment, error), matches func(models.ActivitySegment) bool) ([]models.ActivitySegment, error) {
	s.mu.Lock()
	store := s.store
	waiting := make([]models.ActivitySegment, 0, len(s.pending))
	for _, p := range s.pending {
		if matches(p.seg) {
			waiting = append(waiting, p.seg)
		}
	}
	s.mu.Unlock()
	var segs []models.ActivitySegment
	if store != nil {
		var err error
		if segs, err = stored(store); err != nil {
			return nil, err
		}
	}
	if len(waiting) == 0 {
		return segs, nil
	}
	for _, seg := range waiting {
		segs = withCurrent(segs, seg)
	}
	sort.SliceStable(segs, func(i, j int) bool { return segs[i].StartedAt.Before(segs[j].StartedAt) })
	return segs, nil
}

func (s *Spool) PruneSegments(ctx context.Context, before time.Time) error {
	s.mu.Lock()
	store := s.store
	kept := s.pending[:0:0]
	for _, p := range s.pending {
		if !p.seg.EndedAt.Before(before) {
			kept = append(kept, p)
		}
	}
	s.pending = kept
	s.mu.Unlock()
	if store == nil {
		return nil
	}
	return store.PruneSegments(ctx, before)
}

func send(ctx context.Context, store SegmentStore, seg *models.ActivitySegment) error {
	ctx, cancel := context.WithTimeout(ctx, spoolSendTimeout)
	defer cancel()
	if seg.CreatedAt.IsZero() {
		seg.CreatedAt = seg.StartedAt
	}
	return store.SaveSegment(ctx, seg)
}

func alive(ctx context.Context, store SegmentStore) bool {
	ctx, cancel := context.WithTimeout(ctx, spoolSendTimeout)
	defer cancel()
	at := time.Unix(0, 0)
	_, err := store.ListSegments(ctx, at, at)
	return err == nil
}

func writeJSONFile(path string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode %s: %w", filepath.Base(path), err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("directory of %s: %w", filepath.Base(path), err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("replace %s: %w", filepath.Base(path), err)
	}
	return nil
}
