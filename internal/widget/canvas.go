package widget

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

const (
	roundness    = 0.5522847498
	shadowPasses = 3
)

var ink = rgb(0x1E293B)

type canvas struct {
	img    *image.RGBA
	scale  float64
	origin Point
	fonts  *Fonts
	raster *vector.Rasterizer
}

type vertex struct{ x, y float64 }

type outline struct {
	draw  []func(r *vector.Rasterizer, dx, dy float64)
	low   vertex
	high  vertex
	begun bool
}

func (c *canvas) at(x, y float64) vertex {
	return vertex{x*c.scale - float64(c.origin.X), y*c.scale - float64(c.origin.Y)}
}

func (o *outline) see(points ...vertex) {
	for _, p := range points {
		if !o.begun {
			o.low, o.high, o.begun = p, p, true
			continue
		}
		o.low = vertex{math.Min(o.low.x, p.x), math.Min(o.low.y, p.y)}
		o.high = vertex{math.Max(o.high.x, p.x), math.Max(o.high.y, p.y)}
	}
}

func (o *outline) move(p vertex) {
	o.see(p)
	o.draw = append(o.draw, func(r *vector.Rasterizer, dx, dy float64) { r.MoveTo(float32(p.x-dx), float32(p.y-dy)) })
}

func (o *outline) line(p vertex) {
	o.see(p)
	o.draw = append(o.draw, func(r *vector.Rasterizer, dx, dy float64) { r.LineTo(float32(p.x-dx), float32(p.y-dy)) })
}

func (o *outline) curve(a, b, p vertex) {
	o.see(a, b, p)
	o.draw = append(o.draw, func(r *vector.Rasterizer, dx, dy float64) {
		r.CubeTo(float32(a.x-dx), float32(a.y-dy), float32(b.x-dx), float32(b.y-dy), float32(p.x-dx), float32(p.y-dy))
	})
}

func (o *outline) close() {
	o.draw = append(o.draw, func(r *vector.Rasterizer, _, _ float64) { r.ClosePath() })
}

func (c *canvas) fill(o *outline, col color.NRGBA) {
	if !o.begun || col.A == 0 {
		return
	}
	area := image.Rect(int(math.Floor(o.low.x)), int(math.Floor(o.low.y)), int(math.Ceil(o.high.x))+1, int(math.Ceil(o.high.y))+1)
	area = area.Intersect(c.img.Bounds())
	if area.Empty() {
		return
	}
	if c.raster == nil {
		c.raster = vector.NewRasterizer(area.Dx(), area.Dy())
	} else {
		c.raster.Reset(area.Dx(), area.Dy())
	}
	r := c.raster
	for _, step := range o.draw {
		step(r, float64(area.Min.X), float64(area.Min.Y))
	}
	r.Draw(c.img, area, image.NewUniform(col), image.Point{})
}

func (c *canvas) roundRect(r Rect, radius float64) *outline {
	radius = math.Max(0, math.Min(radius, math.Min(r.W, r.H)/2))
	k := radius * (1 - roundness)
	o := &outline{}
	o.move(c.at(r.X+radius, r.Y))
	o.line(c.at(r.Right()-radius, r.Y))
	o.curve(c.at(r.Right()-k, r.Y), c.at(r.Right(), r.Y+k), c.at(r.Right(), r.Y+radius))
	o.line(c.at(r.Right(), r.Bottom()-radius))
	o.curve(c.at(r.Right(), r.Bottom()-k), c.at(r.Right()-k, r.Bottom()), c.at(r.Right()-radius, r.Bottom()))
	o.line(c.at(r.X+radius, r.Bottom()))
	o.curve(c.at(r.X+k, r.Bottom()), c.at(r.X, r.Bottom()-k), c.at(r.X, r.Bottom()-radius))
	o.line(c.at(r.X, r.Y+radius))
	o.curve(c.at(r.X, r.Y+k), c.at(r.X+k, r.Y), c.at(r.X+radius, r.Y))
	o.close()
	return o
}

func (c *canvas) disk(cx, cy, radius float64) *outline {
	return c.roundRect(Rect{X: cx - radius, Y: cy - radius, W: 2 * radius, H: 2 * radius}, radius)
}

func (c *canvas) ring(cx, cy, outer, inner float64) *outline {
	o := c.disk(cx, cy, outer)
	c.arc(o, cx, cy, inner, 1, 0, true)
	o.close()
	return o
}

func (c *canvas) sector(cx, cy, radius, from, to float64) *outline {
	if to-from >= 1 {
		return c.disk(cx, cy, radius)
	}
	o := &outline{}
	o.move(c.at(cx, cy))
	c.arc(o, cx, cy, radius, from, to, false)
	o.close()
	return o
}

func (c *canvas) arc(o *outline, cx, cy, radius, from, to float64, jump bool) {
	point := func(turn float64) (float64, float64) {
		return cx + radius*math.Sin(2*math.Pi*turn), cy - radius*math.Cos(2*math.Pi*turn)
	}
	steps := max(1, int(math.Ceil(math.Abs(to-from)*8)))
	step := (to - from) / float64(steps)
	k := 4.0 / 3 * math.Tan(2*math.Pi*step/4) * radius
	x, y := point(from)
	if jump {
		o.move(c.at(x, y))
	} else {
		o.line(c.at(x, y))
	}
	for i := range steps {
		a, b := from+step*float64(i), from+step*float64(i+1)
		ax, ay := point(a)
		bx, by := point(b)
		sinA, cosA := math.Sincos(2 * math.Pi * a)
		sinB, cosB := math.Sincos(2 * math.Pi * b)
		o.curve(c.at(ax+k*cosA, ay+k*sinA), c.at(bx-k*cosB, by-k*sinB), c.at(bx, by))
	}
}

func (c *canvas) stroke(width float64, col color.NRGBA, points ...[2]float64) {
	for i := 1; i < len(points); i++ {
		x1, y1, x2, y2 := points[i-1][0], points[i-1][1], points[i][0], points[i][1]
		length := math.Hypot(x2-x1, y2-y1)
		if length == 0 {
			continue
		}
		nx, ny := -(y2-y1)/length*width/2, (x2-x1)/length*width/2
		o := &outline{}
		o.move(c.at(x1+nx, y1+ny))
		o.line(c.at(x2+nx, y2+ny))
		o.line(c.at(x2-nx, y2-ny))
		o.line(c.at(x1-nx, y1-ny))
		o.close()
		c.fill(o, col)
	}
	for _, p := range points {
		c.fill(c.disk(p[0], p[1], width/2), col)
	}
}

func (c *canvas) hairline(x, y, w float64, col color.NRGBA) {
	thick := math.Max(1, math.Round(c.scale)) / c.scale
	top := math.Round(y*c.scale) / c.scale
	c.fill(c.roundRect(Rect{X: x, Y: top, W: w, H: thick}, 0), col)
}

func (c *canvas) layer(opacity float64, paint func(*canvas)) {
	if opacity >= 1 {
		paint(c)
		return
	}
	l := &canvas{img: image.NewRGBA(c.img.Bounds()), scale: c.scale, origin: c.origin, fonts: c.fonts}
	paint(l)
	mask := image.NewUniform(color.Alpha{A: alpha(ink, opacity).A})
	draw.DrawMask(c.img, c.img.Bounds(), l.img, image.Point{}, mask, image.Point{}, draw.Over)
}

func (c *canvas) shadow(r Rect, radius, blur, drop, opacity float64) {
	reach := blur + drop
	area := image.Rect(int(math.Floor((r.X-reach)*c.scale))-int(c.origin.X), int(math.Floor((r.Y-reach)*c.scale))-int(c.origin.Y),
		int(math.Ceil((r.Right()+reach)*c.scale))-int(c.origin.X), int(math.Ceil((r.Bottom()+reach)*c.scale))-int(c.origin.Y))
	moved := r
	moved.Y += drop
	shape := &canvas{img: image.NewRGBA(area), scale: c.scale, origin: c.origin}
	shape.fill(shape.roundRect(moved, radius), rgb(0xFFFFFF))
	mask := image.NewAlpha(area)
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			mask.SetAlpha(x, y, color.Alpha{A: shape.img.RGBAAt(x, y).A})
		}
	}
	blurred(mask, max(1, int(math.Round(blur*c.scale/shadowPasses/2))))
	draw.DrawMask(c.img, area, image.NewUniform(alpha(ink, opacity)), image.Point{}, mask, area.Min, draw.Over)
}

func blurred(m *image.Alpha, reach int) {
	b := m.Bounds()
	line := make([]int, max(b.Dx(), b.Dy()))
	pass := func(start, step, n int) {
		for i := range n {
			line[i] = int(m.Pix[start+i*step])
		}
		sum := 0
		for i := -reach; i <= reach; i++ {
			if i >= 0 && i < n {
				sum += line[i]
			}
		}
		for i := range n {
			m.Pix[start+i*step] = uint8(sum / (2*reach + 1))
			if out := i - reach; out >= 0 {
				sum -= line[out]
			}
			if in := i + reach + 1; in < n {
				sum += line[in]
			}
		}
	}
	for range shadowPasses {
		for y := range b.Dy() {
			pass(y*m.Stride, 1, b.Dx())
		}
		for x := range b.Dx() {
			pass(x, m.Stride, b.Dy())
		}
	}
}

func (c *canvas) text(x, baseline float64, s string, st textStyle) {
	p := c.at(x, baseline)
	c.fonts.draw(c.img, fixed.Point26_6{X: fixed.Int26_6(math.Round(p.x * 64)), Y: fixed.I(int(math.Round(p.y)))}, s, st, c.scale)
}

func (c *canvas) halo(x, baseline float64, s string, st textStyle, spread float64, col color.NRGBA) {
	b := c.img.Bounds()
	probe := &canvas{img: image.NewRGBA(b), scale: c.scale, origin: c.origin, fonts: c.fonts}
	white := st
	white.color = rgb(0xFFFFFF)
	probe.text(x, baseline, s, white)
	mask := image.NewAlpha(b)
	for i := range mask.Pix {
		mask.Pix[i] = probe.img.Pix[i*4+3]
	}
	blurred(mask, max(1, int(math.Round(spread*c.scale/shadowPasses))))
	for i, a := range mask.Pix {
		mask.Pix[i] = uint8(min(255, int(a)*3))
	}
	draw.DrawMask(c.img, b, image.NewUniform(col), image.Point{}, mask, b.Min, draw.Over)
}
