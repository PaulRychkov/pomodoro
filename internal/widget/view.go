package widget

type Mode string

const (
	ModeHidden Mode = ""
	ModeCircle Mode = "overlay"
	ModePill   Mode = "rest"
)

const (
	ActPause     = "overlay-btn-pause"
	ActSkipBreak = "overlay-btn-skip-break"
	ActComplete  = "overlay-btn-complete"
	ActStop      = "overlay-btn-stop"
	ActOpen      = "overlay-open"
	ActOff       = "overlay-off"
	ActPillOpen  = "rest-open"
	ActPillHide  = "rest-hide"
)

const (
	idCircle    = "overlay-circle"
	idSpent     = "spent-sector"
	idDigits    = "overlay-digits"
	idCard      = "overlay-card"
	idHeading   = "overlay-task"
	idPill      = "rest-pill"
	idPillName  = "rest-name"
	idPillClock = "rest-digits"
)

type Tone int

const (
	ToneQuiet Tone = iota
	TonePrimary
	ToneDanger
)

type Button struct {
	ID    string
	Icon  Icon
	Label string
	Tone  Tone
}

type Section struct {
	ID      string
	TotalID string
	ItemID  string
	Title   string
	Total   string
	Empty   string
	Dots    bool
	Parts   []Part
}

type Line struct {
	ID     string
	Text   string
	Strong bool
}

type Card struct {
	Heading  string
	Controls []Button
	Sections []Section
	Lines    []Line
	Links    []Button
}

func (c Card) empty() bool {
	return c.Heading == "" && len(c.Controls) == 0 && len(c.Sections) == 0 && len(c.Lines) == 0 && len(c.Links) == 0
}

type Style struct {
	Size          int
	DigitsSize    int
	ControlsSize  int
	CircleOpacity float64
	DigitsOpacity float64
	ShowDigits    bool
}

type Circle struct {
	Style    Style
	Break    bool
	Paused   bool
	Fraction float64
	Sectors  []Sector
	Digits   string
}

type Pill struct {
	Name    string
	Clock   string
	Outside bool
}

func (p Pill) wider(old Pill) bool {
	return p.Name != old.Name || p.Outside != old.Outside || len(p.Clock) != len(old.Clock)
}

type View struct {
	Mode   Mode
	Circle Circle
	Pill   Pill
	Card   Card
}

type Interaction struct {
	Open  bool
	Hover string
	Press string
}

func (v View) depth(mode Mode) float64 {
	if mode == ModePill {
		return pillHeight
	}
	return float64(v.Circle.Style.Size)
}
