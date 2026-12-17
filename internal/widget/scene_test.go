package widget

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

var wideRoom = Room{Left: -2000, Top: -200, Right: 2000, Bottom: 2000}

func testFonts(t *testing.T) *Fonts {
	t.Helper()
	f, _ := LoadFonts(`C:\Windows\Fonts`)
	if f == nil {
		t.Fatal("no fonts")
	}
	return f
}

func focusView(size, digits int) View {
	return View{
		Mode: ModeCircle,
		Circle: Circle{
			Style:    Style{Size: size, DigitsSize: digits, ControlsSize: 26, CircleOpacity: 0.9, DigitsOpacity: 1, ShowDigits: true},
			Fraction: 0.62, Digits: "15:32",
			Sectors: []Sector{{Shade: usefulShades[0], From: 0.78, To: 1}, {Shade: usefulShades[1], From: 0.7, To: 0.78}},
		},
		Card: Card{
			Heading: "Проект помидоров: переработка оверлея и окна",
			Controls: []Button{
				{ID: ActPause, Icon: IconPause, Label: "Пауза", Tone: TonePrimary},
				{ID: ActComplete, Icon: IconCheck, Label: "Завершить"},
				{ID: ActStop, Icon: IconStop, Label: "Стоп", Tone: ToneDanger},
			},
			Sections: []Section{
				{ID: "useful-pomodoro", TotalID: "pomodoro-total", ItemID: "pomodoro-item", Title: "Этот помидор", Total: "9 мин", Dots: true,
					Parts: []Part{{Name: "Проект помидоров", Seconds: 380, Shade: usefulShades[0]}, {Name: "Английский: чтение статьи про длинные имена", Seconds: 120, Shade: usefulShades[1]}}},
				{ID: "useful-today", TotalID: "today-total", ItemID: "today-item", Title: "Сегодня полезно", Total: "4 ч 10 мин",
					Parts: []Part{{Name: "Проект помидоров", Seconds: 9000}, {Name: "Поиск работы", Seconds: 4200}, {Name: "Другое (3)", Seconds: 1800}}},
			},
			Lines: []Line{{ID: "overlay-now", Text: "Сейчас: код overlay_windows.go в VS Code"}, {ID: "overlay-plan", Text: "По плану сейчас: Английский", Strong: true}},
			Links: []Button{{ID: ActOpen, Label: "Открыть"}, {ID: ActOff, Label: "Выключить", Icon: IconClose, Tone: ToneDanger}},
		},
	}
}

func restView(outside bool) View {
	v := View{Mode: ModePill, Pill: Pill{Name: "Соцсети", Clock: "12:07"},
		Card: Card{Lines: []Line{{ID: "rest-detail", Text: "Telegram: переписка в группе"}, {ID: "rest-plan", Text: "По плану сейчас: Английский", Strong: true}}}}
	if outside {
		v.Pill = Pill{Name: "Слепая печать на клавиатуре Ergo", Clock: "1:02:33", Outside: true}
	}
	return v
}

func element(t *testing.T, s Scene, id string) Element {
	t.Helper()
	for _, e := range s.Elements {
		if e.ID == id {
			return e
		}
	}
	t.Fatalf("no element %s", id)
	return Element{}
}

func (s Scene) pixel(x, y, scale float64) color.RGBA {
	return s.Image.RGBAAt(int(math.Floor(x*scale))-int(s.Origin.X), int(math.Floor(y*scale))-int(s.Origin.Y))
}

func save(t *testing.T, name string, s Scene) {
	t.Helper()
	dir := os.Getenv("WIDGET_SHOTS")
	if dir == "" {
		return
	}
	b := s.Image.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx()*2+60, b.Dy()+40))
	draw.Draw(out, image.Rect(0, 0, b.Dx()+30, b.Dy()+40), image.NewUniform(rgb(0xF1F5F9)), image.Point{}, draw.Src)
	draw.Draw(out, image.Rect(b.Dx()+30, 0, b.Dx()*2+60, b.Dy()+40), image.NewUniform(rgb(0x1F1F1F)), image.Point{}, draw.Src)
	draw.Draw(out, image.Rect(15, 20, 15+b.Dx(), 20+b.Dy()), s.Image, image.Point{}, draw.Over)
	draw.Draw(out, image.Rect(b.Dx()+45, 20, b.Dx()*2+45, 20+b.Dy()), s.Image, image.Point{}, draw.Over)
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, out); err != nil {
		t.Fatal(err)
	}
}

func TestPicturesForTheEye(t *testing.T) {
	f := testFonts(t)
	paused := focusView(80, 14)
	paused.Circle.Paused = true
	big := focusView(180, 32)
	rest := focusView(120, 20)
	rest.Circle.Break, rest.Circle.Sectors = true, nil
	save(t, "circle-80", Compose(focusView(80, 14), Interaction{}, wideRoom, 1.5, f))
	save(t, "circle-80-open", Compose(focusView(80, 14), Interaction{Open: true, Hover: ActComplete}, wideRoom, 1.5, f))
	save(t, "circle-80-paused", Compose(paused, Interaction{}, wideRoom, 1.5, f))
	save(t, "circle-180-open", Compose(big, Interaction{Open: true, Hover: ActOpen}, wideRoom, 1, f))
	save(t, "circle-break", Compose(rest, Interaction{}, wideRoom, 1.5, f))
	save(t, "pill", Compose(restView(false), Interaction{}, wideRoom, 1.5, f))
	save(t, "pill-open", Compose(restView(true), Interaction{Open: true, Hover: ActPillHide}, wideRoom, 1.5, f))
}

func TestCircleStaysOnItsPixelsWhenTheCardOpens(t *testing.T) {
	f := testFonts(t)
	for _, scale := range []float64{1, 1.25, 1.5, 2} {
		for _, size := range []int{60, 80, 97, 180, 600} {
			v := focusView(size, 14)
			closed, open := Compose(v, Interaction{}, wideRoom, scale, f), Compose(v, Interaction{Open: true}, wideRoom, scale, f)
			for y := 0.5; y < float64(size); y += 3 {
				for x := -float64(size)/2 + 0.5; x < float64(size)/2; x += 3 {
					a, b := closed.pixel(x, y, scale), open.pixel(x, y, scale)
					if a != b {
						t.Fatalf("scale %v size %d: pixel %v,%v is %v closed and %v open", scale, size, x, y, a, b)
					}
				}
			}
		}
	}
}

func TestOnlyWhatIsDrawnCatchesTheMouse(t *testing.T) {
	f := testFonts(t)
	s := Compose(focusView(180, 32), Interaction{}, wideRoom, 1.5, f)
	if a := s.pixel(0, 90, 1.5).A; a < 200 {
		t.Fatalf("centre alpha %d", a)
	}
	for _, p := range [][2]float64{{-89, 1}, {88, 178}, {-88, 178}, {88, 2}} {
		if a := s.pixel(p[0], p[1], 1.5).A; a != 0 {
			t.Fatalf("corner %v has alpha %d", p, a)
		}
		if e, ok := s.hit(p[0], p[1]); ok {
			t.Fatalf("corner %v hits %s", p, e.ID)
		}
	}
	if e, ok := s.hit(0, 90); !ok || e.ID != idCircle || !e.Drag {
		t.Fatalf("centre hits %+v %v", e, ok)
	}
}

func TestButtonsAreReachableOnlyInTheOpenCard(t *testing.T) {
	f := testFonts(t)
	v := focusView(80, 14)
	closed, open := Compose(v, Interaction{}, wideRoom, 1.5, f), Compose(v, Interaction{Open: true}, wideRoom, 1.5, f)
	for _, id := range []string{ActPause, ActComplete, ActStop, ActOpen, ActOff} {
		if closed.Has(id) {
			t.Fatalf("%s is there while the card is closed", id)
		}
		e := element(t, open, id)
		hit, ok := open.hit(e.Rect.CentreX(), e.Rect.CentreY())
		if !ok || hit.ID != id {
			t.Fatalf("centre of %s hits %+v", id, hit)
		}
		if e.Rect.W < 60 || e.Rect.H < 30 {
			t.Fatalf("%s is only %vx%v", id, e.Rect.W, e.Rect.H)
		}
	}
}

func TestCardKeepsItsContentInsideAndOnTheScreen(t *testing.T) {
	f := testFonts(t)
	rooms := map[string]Room{
		"middle": wideRoom, "right edge": {Left: -900, Top: -300, Right: 50, Bottom: 900},
		"left edge": {Left: -45, Top: -300, Right: 900, Bottom: 900}, "bottom": {Left: -900, Top: -700, Right: 900, Bottom: 120},
	}
	for name, room := range rooms {
		s := Compose(focusView(80, 14), Interaction{Open: true}, room, 1.5, f)
		card := element(t, s, idCard).Rect
		if card.X < room.Left || card.Right() > room.Right || card.Y < room.Top || card.Bottom() > room.Bottom {
			t.Fatalf("%s: card %+v outside of %+v", name, card, room)
		}
		for _, e := range s.Elements {
			if e.ID == idCircle || e.ID == idDigits || e.ID == idSpent {
				continue
			}
			if e.Rect.X < card.X || e.Rect.Right() > card.Right()+0.5 || e.Rect.Y < card.Y || e.Rect.Bottom() > card.Bottom()+0.5 {
				t.Fatalf("%s: %s %+v sticks out of %+v", name, e.ID, e.Rect, card)
			}
		}
	}
}

func TestCardHeightMatchesTheContent(t *testing.T) {
	f := testFonts(t)
	full := focusView(80, 14)
	cards := map[string]Card{"full": full.Card, "lines only": restView(false).Card, "links only": {Links: full.Card.Links},
		"empty pomodoro": {Heading: "Фокус", Sections: []Section{{Title: "Этот помидор", Total: "0 мин", Empty: "Полезной активности пока не было"}}, Links: full.Card.Links}}
	for name, card := range cards {
		v := full
		v.Card = card
		s := Compose(v, Interaction{Open: true}, wideRoom, 1.5, f)
		frame := element(t, s, idCard).Rect
		lowest := frame.Y
		for _, e := range s.Elements {
			if e.ID != idCard && e.ID != idCircle && e.ID != idDigits && e.ID != idSpent {
				lowest = math.Max(lowest, e.Rect.Bottom())
			}
		}
		if len(card.Links)+len(card.Lines) > 0 && (frame.Bottom()-lowest < 2 || frame.Bottom()-lowest > 18) {
			t.Fatalf("%s: %v px left under the content", name, frame.Bottom()-lowest)
		}
	}
}

func TestPillTakesOnlyTheRoomItNeeds(t *testing.T) {
	f := testFonts(t)
	short, long := Compose(restView(false), Interaction{}, wideRoom, 1.5, f), Compose(restView(true), Interaction{}, wideRoom, 1.5, f)
	if short.Body.W >= long.Body.W || short.Body.H != pillHeight {
		t.Fatalf("short %+v long %+v", short.Body, long.Body)
	}
	hide := element(t, long, ActPillHide).Rect
	if e, _ := long.hit(hide.CentreX(), hide.CentreY()); e.ID != ActPillHide || e.Drag {
		t.Fatalf("the cross hits %+v", e)
	}
	if e, _ := long.hit(long.Body.X+20, 14); e.ID != ActPillOpen || !e.Drag {
		t.Fatalf("the name hits %+v", e)
	}
}

func TestHiddenDigitsAndModes(t *testing.T) {
	f := testFonts(t)
	v := focusView(80, 14)
	v.Circle.Style.ShowDigits = false
	if Compose(v, Interaction{}, wideRoom, 1.5, f).Has(idDigits) {
		t.Fatal("digits are drawn although switched off")
	}
	if s := Compose(View{}, Interaction{Open: true}, wideRoom, 1.5, f); s.Image != nil || len(s.Elements) != 0 {
		t.Fatalf("hidden widget draws %+v", s)
	}
}
