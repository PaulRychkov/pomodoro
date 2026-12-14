package syncer

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/PaulRychkov/pomodoro/internal/models"
)

func TestActivityOfManyDaysGoesPageByPage(t *testing.T) {
	ctx := context.Background()
	laptop, hub := openService(t, "laptop.db"), openService(t, "hub.db")
	mirror := &Mirror{Local: laptop, Hub: hub, Log: zap.NewNop()}
	east := time.FixedZone("east", 5*3600)
	began := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	const total = 3*mirrorBatch + 7
	segments := make([]models.ActivitySegment, total)
	visits := make([]models.BrowserVisit, total)
	for i := range segments {
		at := began.Add(time.Duration(i) * time.Minute)
		if i%2 == 0 {
			at = at.In(east)
		}
		segments[i] = models.ActivitySegment{ID: uuid.New(), StartedAt: at, EndedAt: at.Add(time.Minute), Kind: models.ActivityUseful,
			Source: ownSegments, CreatedAt: at, UpdatedAt: at}
		visits[i] = models.BrowserVisit{VisitedAt: at, URLHash: uuid.NewString(), Origin: "local", CreatedAt: began.Add(time.Duration(i/mirrorBatch) * time.Hour)}
	}
	if err := laptop.DB.CreateInBatches(segments, 50).Error; err != nil {
		t.Fatal(err)
	}
	if err := laptop.DB.CreateInBatches(visits, 50).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := mirror.pushSegments(ctx); err != nil {
			t.Fatal(err)
		}
		if err := mirror.pushVisits(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var gotSegments, gotVisits int64
	hub.DB.Model(&models.ActivitySegment{}).Count(&gotSegments)
	hub.DB.Model(&models.BrowserVisit{}).Count(&gotVisits)
	if gotSegments != total || gotVisits != total {
		t.Fatalf("arrived %d segments and %d visits of %d", gotSegments, gotVisits, total)
	}
	if at := laptop.GetState(ctx, segmentsPushed); !at.Equal(segments[total-1].UpdatedAt) {
		t.Fatalf("the cursor stays at %s", at)
	}
}

func TestTheStartOfTheDayReachesEveryDevice(t *testing.T) {
	laptop, hub, client := laptopAndHub(t)
	once(t, client)
	start := models.DayStart{Date: "2026-12-14", StartsAt: time.Date(2026, 12, 13, 21, 41, 0, 0, time.UTC), Source: "sleep"}
	if _, err := hub.Service.Apply(context.Background(), Changes{Days: []models.DayStart{start}}, true); err != nil {
		t.Fatal(err)
	}
	once(t, client)
	got := rows[models.DayStart](t, laptop, "date = ?", start.Date)
	if len(got) != 1 || !got[0].StartsAt.Equal(start.StartsAt) || got[0].Source != "sleep" {
		t.Fatalf("the start of the day on the laptop: %+v", got)
	}
	once(t, client)
	if back := rows[models.DayStart](t, hub.Service, "date = ?", start.Date); len(back) != 1 || !back[0].StartsAt.Equal(start.StartsAt) {
		t.Fatalf("the start of the day on the server: %+v", back)
	}
}

func manySegments(t *testing.T, svc *Service, n int, from time.Time) []models.ActivitySegment {
	t.Helper()
	out := make([]models.ActivitySegment, n)
	for i := range out {
		at := from.Add(time.Duration(i) * time.Minute)
		out[i] = models.ActivitySegment{ID: uuid.New(), StartedAt: at, EndedAt: at.Add(time.Minute), Kind: models.ActivityUseful, Source: ownSegments, CreatedAt: at, UpdatedAt: at}
	}
	if err := svc.DB.CreateInBatches(out, 50).Error; err != nil {
		t.Fatal(err)
	}
	return out
}

func watchInserts(t *testing.T, svc *Service, slowFrom int64) *int64 {
	t.Helper()
	var sent int64
	before := func(tx *gorm.DB) {
		n := int64(tx.Statement.ReflectValue.Len())
		if slowFrom > 0 && n >= slowFrom {
			<-tx.Statement.Context.Done()
			_ = tx.AddError(tx.Statement.Context.Err())
			return
		}
		sent += n
	}
	if err := svc.DB.Callback().Create().Before("gorm:create").Register("watch", before); err != nil {
		t.Fatal(err)
	}
	return &sent
}

func TestABadConnectionGetsSmallerPages(t *testing.T) {
	laptop, hub := openService(t, "laptop.db"), openService(t, "hub.db")
	manySegments(t, laptop, 260, time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	watchInserts(t, hub, 60)
	mirror := &Mirror{Local: laptop, Hub: hub, Log: zap.NewNop(), patient: 400 * time.Millisecond}
	if err := mirror.pushSegments(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := rows[models.ActivitySegment](t, hub, "source = ?", ownSegments); len(got) != 260 {
		t.Fatalf("%d rows of 260 arrived", len(got))
	}
}

func TestRowsTheHubAlreadyHasAreNotSentAgain(t *testing.T) {
	laptop, hub := openService(t, "laptop.db"), openService(t, "hub.db")
	began := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	old := manySegments(t, laptop, 2*mirrorBatch+30, began)
	if err := hub.DB.CreateInBatches(old, 50).Error; err != nil {
		t.Fatal(err)
	}
	manySegments(t, laptop, 12, began.Add(48*time.Hour))
	sent := watchInserts(t, hub, 0)
	mirror := &Mirror{Local: laptop, Hub: hub, Log: zap.NewNop()}
	if err := mirror.pushSegments(context.Background()); err != nil {
		t.Fatal(err)
	}
	if *sent != 12 {
		t.Fatalf("%d rows sent, only 12 are new", *sent)
	}
}
