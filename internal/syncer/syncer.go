package syncer

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/PaulRychkov/pomodoro/internal/days"
	"github.com/PaulRychkov/pomodoro/internal/models"
)

type Changes struct {
	ServerTime time.Time                 `json:"server_time"`
	More       bool                      `json:"more"`
	Sessions   []models.Session          `json:"sessions"`
	Settings   []SettingsPayload         `json:"settings"`
	Presets    []models.Preset           `json:"presets"`
	Schedule   []models.PresetAssignment `json:"schedule"`
	Tombstones []models.SyncTombstone    `json:"tombstones"`
	Days       []models.DayStart         `json:"days,omitempty"`
}

func (c Changes) empty() bool {
	return len(c.Days) == 0 && len(c.Sessions) == 0 && len(c.Settings) == 0 && len(c.Presets) == 0 && len(c.Schedule) == 0 && len(c.Tombstones) == 0
}

type SettingsPayload struct {
	models.Settings
	UpdatedAt     time.Time `json:"updated_at"`
	ActivityOwner bool      `json:"activity_owner,omitempty"`
}

func (p SettingsPayload) settings() models.Settings {
	s := p.Settings
	s.ID = 1
	s.UpdatedAt = p.UpdatedAt
	return s
}

type ApplyResult struct {
	Upserted int `json:"upserted"`
	Deleted  int `json:"deleted"`
	Skipped  int `json:"skipped"`
}

type Service struct {
	DB  *gorm.DB
	Log *zap.Logger
	Hub bool
}

type arrival struct {
	rows       string
	tombstones string
}

func (s *Service) order() arrival {
	if s.Hub {
		return arrival{rows: "received_at", tombstones: "received_at"}
	}
	return arrival{rows: "updated_at", tombstones: "deleted_at"}
}

func (s *Service) clock(ctx context.Context) (time.Time, error) {
	if !s.Hub {
		return time.Now().UTC(), nil
	}
	var now time.Time
	if err := s.DB.WithContext(ctx).Raw("SELECT clock_timestamp()").Scan(&now).Error; err != nil {
		return time.Time{}, fmt.Errorf("clock of the hub: %w", err)
	}
	return now.UTC(), nil
}

func (s *Service) Collect(ctx context.Context, since time.Time, limit int) (Changes, error) {
	now, err := s.clock(ctx)
	if err != nil {
		return Changes{}, err
	}
	out := Changes{ServerTime: now}
	db := s.DB.WithContext(ctx)
	by := s.order()
	if err := s.collectSessions(ctx, since, limit, &out); err != nil {
		return out, err
	}
	var settings []models.Settings
	if err := db.Where(by.rows+" > ?", since).Find(&settings).Error; err != nil {
		return out, fmt.Errorf("collect settings: %w", err)
	}
	for _, s := range settings {
		out.Settings = append(out.Settings, SettingsPayload{Settings: s, UpdatedAt: s.UpdatedAt})
	}
	if err := db.Where(by.rows+" > ?", since).Order(by.rows).Find(&out.Presets).Error; err != nil {
		return out, fmt.Errorf("collect presets: %w", err)
	}
	if err := db.Where(by.rows+" > ?", since).Find(&out.Schedule).Error; err != nil {
		return out, fmt.Errorf("collect schedule: %w", err)
	}
	if err := db.Where(by.tombstones+" > ?", since).Order(by.tombstones).Find(&out.Tombstones).Error; err != nil {
		return out, fmt.Errorf("collect tombstones: %w", err)
	}
	if err := db.Where(by.rows+" > ?", since).Order("date").Find(&out.Days).Error; err != nil {
		return out, fmt.Errorf("collect the starts of days: %w", err)
	}
	return out, nil
}

type arrivedSession struct {
	models.Session `gorm:"embedded"`
	ArrivedAt      time.Time `gorm:"column:arrived_at"`
}

func (s *Service) collectSessions(ctx context.Context, since time.Time, limit int, out *Changes) error {
	by := s.order().rows
	read := func(scope func(*gorm.DB) *gorm.DB) ([]arrivedSession, error) {
		var rows []arrivedSession
		q := s.DB.WithContext(ctx).Model(&models.Session{}).Select("*, "+by+" AS arrived_at").Where(by+" > ?", since).Order(by)
		if err := scope(q).Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("collect sessions: %w", err)
		}
		return rows, nil
	}
	rows, err := read(func(q *gorm.DB) *gorm.DB {
		if limit > 0 {
			return q.Limit(limit + 1)
		}
		return q
	})
	if err != nil {
		return err
	}
	if limit > 0 && len(rows) > limit {
		border := rows[limit].ArrivedAt
		end := limit
		for end > 0 && rows[end-1].ArrivedAt.Equal(border) {
			end--
		}
		if end > 0 {
			rows = rows[:end]
		} else if rows, err = read(func(q *gorm.DB) *gorm.DB { return q.Where(by+" <= ?", border) }); err != nil {
			return err
		}
		out.More = true
		out.ServerTime = rows[len(rows)-1].ArrivedAt.UTC()
	}
	for i := range rows {
		out.Sessions = append(out.Sessions, rows[i].Session)
	}
	return nil
}

func (s *Service) Apply(ctx context.Context, in Changes, recordTombstones bool) (ApplyResult, error) {
	var res ApplyResult
	db := s.DB.WithContext(ctx)
	for i := range in.Presets {
		if err := s.upsertByKey(db, &models.Preset{}, "id = ?", in.Presets[i].ID.String(), in.Presets[i].UpdatedAt, &in.Presets[i], &res); err != nil {
			return res, err
		}
	}
	for i := range in.Schedule {
		if err := s.upsertByKey(db, &models.PresetAssignment{}, "weekday = ?", in.Schedule[i].Weekday, in.Schedule[i].UpdatedAt, &in.Schedule[i], &res); err != nil {
			return res, err
		}
	}
	for i := range in.Sessions {
		if err := s.upsertByKey(db, &models.Session{}, "id = ?", in.Sessions[i].ID.String(), in.Sessions[i].UpdatedAt, &in.Sessions[i], &res); err != nil {
			return res, err
		}
	}
	for i := range in.Settings {
		if err := s.applySettings(db, in.Settings[i], &res); err != nil {
			return res, err
		}
	}
	for i := range in.Tombstones {
		if err := s.applyTombstone(db, in.Tombstones[i], recordTombstones, &res); err != nil {
			return res, err
		}
	}
	moved, err := days.Save(ctx, s.DB, in.Days)
	if err != nil {
		return res, err
	}
	res.Upserted += moved
	return res, nil
}

func (s *Service) upsertByKey(db *gorm.DB, model any, cond string, key any, incomingAt time.Time, in any, res *ApplyResult) error {
	tx := db.Session(&gorm.Session{SkipHooks: true})
	row := map[string]any{}
	err := db.Model(model).Select("updated_at").Where(cond, key).Take(&row).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return s.settle(tx.Create(in).Error, key, func() { res.Upserted++ }, res)
	case err != nil:
		return fmt.Errorf("read row %v: %w", key, err)
	}
	if !incomingAt.After(timeOf(row["updated_at"])) {
		res.Skipped++
		return nil
	}
	err = tx.Model(model).Where(cond, key).Select("*").Omit("created_at").UpdateColumns(in).Error
	return s.settle(err, key, func() { res.Upserted++ }, res)
}

func (s *Service) settle(err error, key any, done func(), res *ApplyResult) error {
	switch {
	case err == nil:
		done()
	case refused(err):
		s.Log.Warn("sync: строка не применена", zap.Any("key", key), zap.Error(err))
		res.Skipped++
	default:
		return fmt.Errorf("write row %v: %w", key, err)
	}
	return nil
}

func timeOf(raw any) time.Time {
	switch v := raw.(type) {
	case time.Time:
		return v
	case string:
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05.999999999"} {
			if at, err := time.Parse(layout, v); err == nil {
				return at
			}
		}
	}
	return time.Time{}
}

func (s *Service) applySettings(db *gorm.DB, p SettingsPayload, res *ApplyResult) error {
	in := p.settings()
	var local models.Settings
	err := db.Where("id = ?", 1).Take(&local).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
	case err != nil:
		return fmt.Errorf("read settings: %w", err)
	case !yielded(local) && !(s.Hub && p.ActivityOwner):
		in.Activity = local.Activity
	}
	return s.upsertByKey(db, &models.Settings{}, "id = ?", 1, in.UpdatedAt, &in, res)
}

func yielded(s models.Settings) bool {
	return !s.UpdatedAt.After(time.Unix(0, 0))
}

func (s *Service) YieldSettings(ctx context.Context) error {
	err := s.DB.WithContext(ctx).Model(&models.Settings{}).Where("id = ? AND updated_at <= created_at", 1).
		UpdateColumn("updated_at", time.Unix(0, 0).UTC()).Error
	if err != nil {
		return fmt.Errorf("yield settings to the server: %w", err)
	}
	return nil
}

func (s *Service) applyTombstone(db *gorm.DB, ts models.SyncTombstone, record bool, res *ApplyResult) error {
	var q *gorm.DB
	switch ts.Table {
	case "presets":
		q = db.Where("id = ? AND updated_at <= ?", ts.RowID, ts.DeletedAt).Delete(&models.Preset{})
	case "preset_schedule":
		weekday, err := strconv.Atoi(ts.RowID)
		if err != nil {
			res.Skipped++
			return nil
		}
		q = db.Where("weekday = ? AND updated_at <= ?", weekday, ts.DeletedAt).Delete(&models.PresetAssignment{})
	case "sessions":
		q = db.Where("id = ? AND updated_at <= ?", ts.RowID, ts.DeletedAt).Delete(&models.Session{})
	case "activity_segments":
		q = db.Where("id = ? AND updated_at <= ?", ts.RowID, ts.DeletedAt).Delete(&models.ActivitySegment{})
	default:
		res.Skipped++
		return nil
	}
	err := s.settle(q.Error, ts.Table+" "+ts.RowID, func() {
		if q.RowsAffected > 0 {
			res.Deleted++
		}
	}, res)
	if err != nil || !record {
		return err
	}
	if err := db.Create(&models.SyncTombstone{Table: ts.Table, RowID: ts.RowID, DeletedAt: ts.DeletedAt}).Error; err != nil {
		return fmt.Errorf("record tombstone %s %s: %w", ts.Table, ts.RowID, err)
	}
	return nil
}

func (s *Service) GetState(ctx context.Context, key string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s.getText(ctx, key))
	if err != nil {
		return time.Time{}
	}
	return t
}

func (s *Service) getText(ctx context.Context, key string) string {
	var st models.SyncState
	if err := s.DB.WithContext(ctx).Where("key = ?", key).Limit(1).Find(&st).Error; err != nil {
		return ""
	}
	return st.Value
}

func (s *Service) PullCursor(ctx context.Context) (time.Time, error) {
	db := s.DB.WithContext(ctx)
	var schema string
	if err := db.Raw("SELECT CAST(max(version) AS text) FROM schema_migrations").Scan(&schema).Error; err != nil {
		return time.Time{}, fmt.Errorf("schema version: %w", err)
	}
	var pulled models.SyncState
	if err := db.Where("key = ?", pulledSchema).Limit(1).Find(&pulled).Error; err != nil {
		return time.Time{}, fmt.Errorf("schema of the last pull: %w", err)
	}
	if pulled.Value == schema {
		return s.GetState(ctx, pullCursor), nil
	}
	return time.Time{}, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("key IN ?", []string{pullCursor, pullPage}).Delete(&models.SyncState{}).Error; err != nil {
			return fmt.Errorf("pull everything again: %w", err)
		}
		return tx.Save(&models.SyncState{Key: pulledSchema, Value: schema}).Error
	})
}

func (s *Service) SetState(ctx context.Context, key string, t time.Time) {
	s.setText(ctx, key, t.UTC().Format(time.RFC3339Nano))
}

func (s *Service) setText(ctx context.Context, key, value string) {
	st := models.SyncState{Key: key, Value: value}
	if err := s.DB.WithContext(ctx).Save(&st).Error; err != nil {
		s.Log.Warn("sync: курсор не сохранён", zap.String("key", key), zap.Error(err))
	}
}
