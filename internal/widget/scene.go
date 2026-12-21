package widget

import (
	"fmt"
	"image"
	"math"
)

const (
	cardWidth      = 248
	pillCardWidth  = 264
	cardGap        = 8
	cardPad        = 12
	cardRadius     = 12
	cardBlur       = 10
	cardDrop       = 2
	blockGap       = 10
	rowHeight      = 20
	headingHeight  = 20
	controlGap     = 6
	controlCaption = 18
	linkHeight     = 30
	dotSize        = 8
	dotGap         = 8
	valueGap       = 10
	pillHeight     = 28
	pillPad        = 12
	pillGap        = 8
	pillNameLimit  = 132
	pillCloseWidth = 26
	digitsHalo     = 3
	rimWidth       = 1.5
)

var (
	bright     = rgb(0x00ADD8)
	deep       = rgb(0x007D9C)
	light      = rgb(0x5DC9E2)
	muted      = rgb(0x64748B)
	surface    = rgb(0xFFFFFF)
	tint       = rgb(0xE6F7FB)
	tintActive = rgb(0xDBF4FA)
	line       = rgb(0xE2E8F0)
	danger     = rgb(0xEF4444)

	headingText = textStyle{size: 13, bold: true, color: ink}
	strongText  = textStyle{size: 12, bold: true, color: ink}
	valueText   = textStyle{size: 12, bold: true, color: deep}
	plainText   = textStyle{size: 12, color: ink}
	quietText   = textStyle{size: 12, color: muted}
	adviceText  = textStyle{size: 12, bold: true, color: deep}
)

type Element struct {
	ID     string
	Text   string
	Rect   Rect
	Round  bool
	Action bool
	Drag   bool
}

type Scene struct {
	Origin   Point
	Image    *image.RGBA
	Elements []Element
	Body     Rect
}

type sceneBuilder struct {
	fonts    *Fonts
	scale    float64
	state    Interaction
	elements []Element
	paint    []func(*canvas)
	bounds   Rect
}

func Compose(v View, state Interaction, room Room, scale float64, fonts *Fonts) Scene {
	b := &sceneBuilder{fonts: fonts, scale: scale, state: state}
	var body Rect
	width := float64(cardWidth)
	switch v.Mode {
	case ModeCircle:
		body = b.circle(v.Circle)
	case ModePill:
		body = b.pill(v.Pill)
		width = pillCardWidth
	default:
		return Scene{}
	}
	if state.Open && !v.Card.empty() {
		b.card(v.Card, width, v.Circle.Style.ControlsSize, body, room)
	}
	scene := b.render()
	scene.Body = body
	return scene
}

func (b *sceneBuilder) render() Scene {
	low := Point{X: int32(math.Floor(b.bounds.X * b.scale)), Y: int32(math.Floor(b.bounds.Y * b.scale))}
	high := Point{X: int32(math.Ceil(b.bounds.Right() * b.scale)), Y: int32(math.Ceil(b.bounds.Bottom() * b.scale))}
	c := &canvas{img: image.NewRGBA(image.Rect(0, 0, int(high.X-low.X), int(high.Y-low.Y))), scale: b.scale, origin: low, fonts: b.fonts}
	for _, paint := range b.paint {
		paint(c)
	}
	return Scene{Origin: low, Image: c.img, Elements: b.elements}
}

func (b *sceneBuilder) add(paint func(*canvas)) { b.paint = append(b.paint, paint) }

func (b *sceneBuilder) element(e Element) { b.elements = append(b.elements, e) }

func (b *sceneBuilder) take(r Rect) { b.bounds = b.bounds.union(r) }

func (b *sceneBuilder) label(id, text string, x, baseline, limit float64, st textStyle) float64 {
	shown := b.fonts.fit(text, st, b.scale, limit)
	width := b.fonts.width(shown, st, b.scale)
	b.add(func(c *canvas) { c.text(x, baseline, shown, st) })
	if id != "" {
		b.element(Element{ID: id, Text: text, Rect: Rect{X: x, Y: baseline - st.size, W: width, H: st.size * 1.3}})
	}
	return width
}

func circleBody(v Circle) Rect {
	size := float64(v.Style.Size)
	return Rect{X: -size / 2, W: size, H: size}
}

func Body(v View, scale float64, fonts *Fonts) Rect {
	switch v.Mode {
	case ModeCircle:
		return circleBody(v.Circle)
	case ModePill:
		return measurePill(v.Pill, scale, fonts).body
	}
	return Rect{}
}

func (b *sceneBuilder) circle(v Circle) Rect {
	size := float64(v.Style.Size)
	body := circleBody(v)
	b.take(body)
	b.element(Element{ID: idCircle, Rect: body, Round: true, Drag: true})
	for _, s := range v.Sectors {
		b.element(Element{ID: idSpent, Text: fmt.Sprintf("%.2f–%.2f", s.From, s.To)})
	}
	cy, radius := size/2, size/2-rimWidth
	filling := bright
	if v.Break {
		filling = light
	}
	left := clamp01(v.Fraction)
	b.add(func(c *canvas) {
		c.layer(v.Style.CircleOpacity, func(c *canvas) {
			c.fill(c.disk(0, cy, size/2), surface)
			c.fill(c.disk(0, cy, radius), alpha(filling, 0.18))
			for _, s := range v.Sectors {
				c.fill(c.sector(0, cy, radius, s.From, s.To), alpha(s.Shade, 0.5))
			}
			if left > slimSector {
				c.fill(c.sector(0, cy, radius, 0, left), filling)
			}
		})
	})
	if v.Style.ShowDigits && v.Digits != "" {
		b.digits(v, cy)
	}
	return body
}

func (b *sceneBuilder) digits(v Circle, cy float64) {
	st := textStyle{size: float64(v.Style.DigitsSize), bold: true, color: rgb(0x0F172A)}
	width := b.fonts.width(v.Digits, st, b.scale)
	mark := 0.0
	if v.Paused {
		mark = st.size * 0.95
	}
	x, baseline := -(width+mark)/2+mark, cy+st.size*0.36
	b.element(Element{ID: idDigits, Text: v.Digits, Rect: Rect{X: x, Y: cy - st.size/2, W: width, H: st.size}})
	b.add(func(c *canvas) {
		c.layer(v.Style.DigitsOpacity, func(c *canvas) {
			c.halo(x, baseline, v.Digits, st, digitsHalo, alpha(surface, 0.9))
			if v.Paused {
				c.icon(IconPause, x-mark*0.56, cy, st.size*0.95, st.color)
			}
			c.text(x, baseline, v.Digits, st)
		})
	})
}

type pillShape struct {
	body       Rect
	nameStyle  textStyle
	nameWidth  float64
	clockWidth float64
}

func measurePill(v Pill, scale float64, fonts *Fonts) pillShape {
	nameStyle := textStyle{size: 12, color: muted}
	if v.Outside {
		nameStyle = textStyle{size: 12, bold: true, color: deep}
	}
	nameWidth := fonts.width(fonts.fit(v.Name, nameStyle, scale, pillNameLimit), nameStyle, scale)
	clockWidth := math.Ceil(fonts.width(v.Clock, strongText, scale))
	width := math.Ceil((pillPad+nameWidth+pillGap+clockWidth+pillCloseWidth)/2) * 2
	return pillShape{body: Rect{X: -width / 2, W: width, H: pillHeight}, nameStyle: nameStyle, nameWidth: nameWidth, clockWidth: clockWidth}
}

func (b *sceneBuilder) pill(v Pill) Rect {
	shape := measurePill(v, b.scale, b.fonts)
	body, nameStyle, nameWidth, clockWidth := shape.body, shape.nameStyle, shape.nameWidth, shape.clockWidth
	width := body.W
	b.take(body)
	hot := b.state.Hover == ActPillHide
	opened := b.state.Hover == ActPillOpen
	b.add(func(c *canvas) {
		c.fill(c.roundRect(body, pillHeight/2), line)
		fill := surface
		if opened {
			fill = tint
		}
		c.fill(c.roundRect(body.grown(-1/c.scale), pillHeight/2), fill)
	})
	hide := Rect{X: body.Right() - pillCloseWidth, W: pillCloseWidth, H: pillHeight}
	b.element(Element{ID: idPill, Rect: body})
	b.element(Element{ID: ActPillOpen, Text: v.Name, Rect: Rect{X: body.X, W: width - pillCloseWidth, H: pillHeight}, Action: true, Drag: true})
	b.element(Element{ID: ActPillHide, Rect: hide, Action: true})
	baseline := pillHeight/2 + 4.3
	b.label(idPillName, v.Name, body.X+pillPad, baseline, pillNameLimit, nameStyle)
	b.label(idPillClock, v.Clock, body.X+pillPad+nameWidth+pillGap, baseline, clockWidth+1, strongText)
	b.add(func(c *canvas) {
		col := muted
		if hot {
			col = danger
		}
		c.icon(IconClose, hide.CentreX()-2, hide.CentreY(), 12, col)
	})
	return body
}

func (b *sceneBuilder) card(v Card, width float64, controls int, owner Rect, room Room) {
	height := cardHeight(v, float64(controls))
	frame := cardPlace(width, height, cardGap, owner, room)
	b.take(frame.grown(cardBlur + cardDrop))
	b.element(Element{ID: idCard, Rect: frame})
	b.add(func(c *canvas) {
		c.shadow(frame, cardRadius, cardBlur, cardDrop, 0.22)
		c.fill(c.roundRect(frame, cardRadius), surface)
	})
	x, inner := frame.X+cardPad, width-2*cardPad
	y := frame.Y + cardPad
	divide := func() {
		at := y + blockGap/2
		b.add(func(c *canvas) { c.hairline(x, at, inner, line) })
		y += blockGap
	}
	first := true
	block := func() {
		if !first {
			divide()
		}
		first = false
	}
	if v.Heading != "" {
		first = false
		b.label(idHeading, v.Heading, x, y+14, inner, headingText)
		y += headingHeight
	}
	if len(v.Controls) > 0 {
		y += controlGap
		b.controls(v.Controls, x, y, inner, float64(controls))
		y += float64(controls) + controlCaption
		first = false
	}
	for _, s := range v.Sections {
		block()
		y = b.section(s, x, y, inner)
	}
	if len(v.Lines) > 0 {
		block()
		for _, l := range v.Lines {
			st := plainText
			if l.Strong {
				st = adviceText
			}
			b.label(l.ID, l.Text, x, y+14, inner, st)
			y += rowHeight
		}
	}
	if len(v.Links) > 0 {
		block()
		b.links(v.Links, x, y, inner)
	}
}

func cardHeight(v Card, controls float64) float64 {
	h := float64(2 * cardPad)
	blocks := 0
	if v.Heading != "" {
		h += headingHeight
	}
	if len(v.Controls) > 0 {
		h += controlGap + controls + controlCaption
	}
	headed := v.Heading != "" || len(v.Controls) > 0
	for _, s := range v.Sections {
		h += rowHeight + float64(len(s.Parts))*rowHeight
		if len(s.Parts) == 0 && s.Empty != "" {
			h += rowHeight
		}
		blocks++
	}
	if len(v.Lines) > 0 {
		h += float64(len(v.Lines)) * rowHeight
		blocks++
	}
	if len(v.Links) > 0 {
		h += linkHeight - cardPad/2
		blocks++
	}
	if !headed && blocks > 0 {
		blocks--
	}
	return h + float64(blocks)*blockGap
}

func (b *sceneBuilder) section(s Section, x, y, width float64) float64 {
	total := b.fonts.width(s.Total, valueText, b.scale)
	b.label(s.ID, s.Title, x, y+14, width-total-valueGap, strongText)
	b.label(s.TotalID, s.Total, x+width-total, y+14, total+1, valueText)
	y += rowHeight
	if len(s.Parts) == 0 && s.Empty != "" {
		b.label("", s.Empty, x, y+14, width, quietText)
		return y + rowHeight
	}
	for _, p := range s.Parts {
		value := Spent(p.Seconds)
		valueWidth := b.fonts.width(value, quietText, b.scale)
		left := x
		if s.Dots {
			shade, cy := p.Shade, y+rowHeight/2
			b.add(func(c *canvas) { c.fill(c.disk(x+dotSize/2, cy, dotSize/2), shade) })
			left += dotSize + dotGap
		}
		b.label(s.ItemID, p.Name, left, y+14, x+width-valueWidth-valueGap-left, plainText)
		b.label("", value, x+width-valueWidth, y+14, valueWidth+1, quietText)
		y += rowHeight
	}
	return y
}

func (b *sceneBuilder) controls(list []Button, x, y, width, size float64) {
	column := width / float64(len(list))
	for i, item := range list {
		area := Rect{X: x + column*float64(i), Y: y - controlGap/2, W: column, H: size + controlCaption}
		cx, cy := area.CentreX(), y+size/2
		hot := b.state.Hover == item.ID
		b.element(Element{ID: item.ID, Text: item.Label, Rect: area, Action: true})
		b.add(func(c *canvas) {
			fill, mark := tint, deep
			switch item.Tone {
			case TonePrimary:
				fill, mark = deep, surface
				if hot {
					fill = ink
				}
			case ToneDanger:
				mark = danger
				if hot {
					fill, mark = danger, surface
				}
			default:
				if hot {
					fill, mark = deep, surface
				}
			}
			c.fill(c.disk(cx, cy, size/2), fill)
			c.icon(item.Icon, cx, cy, size*0.58, mark)
		})
		st := quietText
		if hot {
			st = plainText
		}
		shown := b.fonts.fit(item.Label, st, b.scale, column-2)
		half := b.fonts.width(shown, st, b.scale) / 2
		baseline := y + size + 14
		b.add(func(c *canvas) { c.text(cx-half, baseline, shown, st) })
	}
}

func (b *sceneBuilder) links(list []Button, x, y, width float64) {
	column := width / float64(len(list))
	for i, item := range list {
		area := Rect{X: x + column*float64(i), Y: y - blockGap/2 + 2, W: column, H: linkHeight}
		hot := b.state.Hover == item.ID
		b.element(Element{ID: item.ID, Text: item.Label, Rect: area, Action: true})
		st := textStyle{size: 12, bold: true, color: deep}
		if item.Tone == ToneDanger {
			st.color = ink
		}
		mark := 0.0
		if item.Tone == ToneDanger {
			mark = 16
		}
		text := b.fonts.width(item.Label, st, b.scale)
		left := area.CentreX() - (text+mark)/2
		b.add(func(c *canvas) {
			if hot {
				c.fill(c.roundRect(area, 8), tintActive)
			}
			if mark > 0 {
				c.icon(item.Icon, left+5, area.CentreY(), 12, danger)
			}
			c.text(left+mark, area.CentreY()+4.3, item.Label, st)
		})
	}
}

func (s Scene) hit(x, y float64) (Element, bool) {
	for i := len(s.Elements) - 1; i >= 0; i-- {
		e := s.Elements[i]
		if !e.Action && !e.Drag {
			continue
		}
		if !e.Rect.contains(x, y) {
			continue
		}
		if e.Round && math.Hypot(x-e.Rect.CentreX(), y-e.Rect.CentreY()) > e.Rect.W/2 {
			continue
		}
		return e, true
	}
	return Element{}, false
}

func (s Scene) Has(id string) bool {
	for _, e := range s.Elements {
		if e.ID == id {
			return true
		}
	}
	return false
}
