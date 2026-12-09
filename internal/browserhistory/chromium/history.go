package chromium

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ncruces/go-sqlite3/driver"

	"github.com/PaulRychkov/pomodoro/internal/browserhistory"
)

const unixEpochInWebKitMicros int64 = 11644473600 * 1_000_000

const coreTransitionMask = 0xFF

var coreTransitionNames = []string{
	"link", "typed", "auto_bookmark", "auto_subframe", "manual_subframe", "generated",
	"auto_toplevel", "form_submit", "reload", "keyword", "keyword_generated",
}

var snapshotCompanionSuffixes = []string{"-journal", "-wal"}

var dsnPathEscaper = strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23")

type Row struct {
	ID                  int64
	VisitTime           int64
	URL                 string
	Title               string
	DurationMicros      int64
	Transition          int64
	OriginatorCacheGUID string
}

func FromWebKit(micros int64) time.Time {
	return time.UnixMicro(micros - unixEpochInWebKitMicros).UTC()
}

func ToWebKit(t time.Time) int64 {
	return t.UnixMicro() + unixEpochInWebKitMicros
}

func TransitionName(transition int64) string {
	core := transition & coreTransitionMask
	if int(core) < len(coreTransitionNames) {
		return coreTransitionNames[core]
	}
	return strconv.FormatInt(core, 10)
}

func IsSubframe(transition int64) bool {
	name := TransitionName(transition)
	return name == "auto_subframe" || name == "manual_subframe"
}

func ReadVisits(ctx context.Context, historyPath string, after browserhistory.Cursor, floor int64) ([]Row, browserhistory.Cursor, error) {
	dir, err := os.MkdirTemp("", "pomodoro-history-")
	if err != nil {
		return nil, after, fmt.Errorf("temp dir for history snapshot: %w", err)
	}
	defer os.RemoveAll(dir)
	snapshot := filepath.Join(dir, historyFileName)
	if err := copySnapshot(historyPath, snapshot); err != nil {
		return nil, after, err
	}
	db, err := driver.Open(snapshotDSN(snapshot))
	if err != nil {
		return nil, after, fmt.Errorf("open history snapshot: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	return queryVisits(ctx, db, after, floor)
}

func queryVisits(ctx context.Context, db *sql.DB, after browserhistory.Cursor, floor int64) ([]Row, browserhistory.Cursor, error) {
	var newestID int64
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM visits`).Scan(&newestID); err != nil {
		return nil, after, fmt.Errorf("read newest visit id: %w", err)
	}
	if newestID < after.VisitID {
		after.VisitID = 0
	}
	origin, err := originatorExpression(ctx, db)
	if err != nil {
		return nil, after, err
	}
	rows, err := db.QueryContext(ctx, `SELECT v.id, v.visit_time, COALESCE(u.url, ''), COALESCE(u.title, ''),
		COALESCE(v.visit_duration, 0), COALESCE(v.transition, 0), `+origin+`
		FROM visits v JOIN urls u ON u.id = v.url
		WHERE v.visit_time >= ? AND (v.visit_time > ? OR v.id > ?)
		ORDER BY v.visit_time, v.id`, floor, after.VisitTime, after.VisitID)
	if err != nil {
		return nil, after, fmt.Errorf("query visits: %w", err)
	}
	defer rows.Close()
	next := after
	var out []Row
	for rows.Next() {
		var r Row
		if err := rows.Scan(&r.ID, &r.VisitTime, &r.URL, &r.Title, &r.DurationMicros, &r.Transition, &r.OriginatorCacheGUID); err != nil {
			return nil, after, fmt.Errorf("scan visit: %w", err)
		}
		next.VisitTime = max(next.VisitTime, r.VisitTime)
		next.VisitID = max(next.VisitID, r.ID)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, after, fmt.Errorf("read visits: %w", err)
	}
	return out, next, nil
}

func originatorExpression(ctx context.Context, db *sql.DB) (string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info('visits')`)
	if err != nil {
		return "", fmt.Errorf("read visits columns: %w", err)
	}
	defer rows.Close()
	hasOriginator := false
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return "", fmt.Errorf("scan visits column: %w", err)
		}
		hasOriginator = hasOriginator || name == "originator_cache_guid"
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("read visits columns: %w", err)
	}
	if hasOriginator {
		return "COALESCE(v.originator_cache_guid, '')", nil
	}
	return "''", nil
}

func snapshotDSN(path string) string {
	return "file:" + dsnPathEscaper.Replace(filepath.ToSlash(path)) + "?_pragma=query_only(1)"
}

func copySnapshot(source, target string) error {
	if err := copyFile(source, target); err != nil {
		return fmt.Errorf("copy history: %w", err)
	}
	for _, suffix := range snapshotCompanionSuffixes {
		err := copyFile(source+suffix, target+suffix)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("copy history%s: %w", suffix, err)
		}
	}
	return nil
}

func copyFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func fingerprint(historyPath string) string {
	var b strings.Builder
	for _, suffix := range append([]string{""}, snapshotCompanionSuffixes...) {
		info, err := os.Stat(historyPath + suffix)
		if err != nil {
			b.WriteString(suffix + ":none;")
			continue
		}
		fmt.Fprintf(&b, "%s:%d:%d;", suffix, info.Size(), info.ModTime().UnixNano())
	}
	return b.String()
}
