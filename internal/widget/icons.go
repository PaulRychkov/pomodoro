package widget

import "image/color"

type Icon int

const (
	IconPause Icon = iota
	IconPlay
	IconSkip
	IconCheck
	IconStop
	IconClose
)

const iconGrid = 24

func (c *canvas) icon(kind Icon, centreX, centreY, size float64, col color.NRGBA) {
	k := size / iconGrid
	x := func(v float64) float64 { return centreX + (v-iconGrid/2)*k }
	y := func(v float64) float64 { return centreY + (v-iconGrid/2)*k }
	bar := func(left, top, w, h, radius float64) {
		c.fill(c.roundRect(Rect{X: x(left), Y: y(top), W: w * k, H: h * k}, radius*k), col)
	}
	triangle := func(left, top, right, bottom float64) {
		o := &outline{}
		o.move(c.at(x(left), y(top)))
		o.line(c.at(x(right), y((top+bottom)/2)))
		o.line(c.at(x(left), y(bottom)))
		o.close()
		c.fill(o, col)
	}
	lines := func(width float64, points ...[2]float64) {
		moved := make([][2]float64, len(points))
		for i, p := range points {
			moved[i] = [2]float64{x(p[0]), y(p[1])}
		}
		c.stroke(width*k, col, moved...)
	}
	switch kind {
	case IconPause:
		bar(6, 5, 4, 14, 1.2)
		bar(14, 5, 4, 14, 1.2)
	case IconPlay:
		triangle(7.5, 4.5, 20, 19.5)
	case IconSkip:
		triangle(5, 5, 16, 19)
		bar(16.5, 5, 2.8, 14, 1)
	case IconCheck:
		lines(2.4, [2]float64{5, 12.6}, [2]float64{10, 17.4}, [2]float64{19.5, 7})
	case IconStop:
		bar(6, 6, 12, 12, 2)
	case IconClose:
		lines(2.2, [2]float64{6.5, 6.5}, [2]float64{17.5, 17.5})
		lines(2.2, [2]float64{17.5, 6.5}, [2]float64{6.5, 17.5})
	}
}
