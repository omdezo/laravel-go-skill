package charts

import (
	"fmt"
	"math"
)

type Point struct {
	Label string
	Value int64
}

type Bar struct {
	X, Y, W, H float64
	LabelX     float64
	Label      string
	Value      int64
	ShowLabel  bool
}

type Gridline struct {
	Y, TextY float64
	Value    int64
}

type BarChart struct {
	Width, Height, PlotTop, PlotBottom, PlotLeft, LabelY float64
	Bars                                                 []Bar
	Gridlines                                            []Gridline
}

func Bars(points []Point, width, height float64) BarChart {
	const top, bottom, left = 12.0, 26.0, 56.0

	chart := BarChart{Width: width, Height: height, PlotTop: top, PlotBottom: height - bottom, PlotLeft: left, LabelY: height - 8}
	if len(points) == 0 {
		return chart
	}

	ceiling := niceCeiling(maxValue(points))
	plotHeight := chart.PlotBottom - top
	slot := (width - left) / float64(len(points))
	labelEvery := int(math.Ceil(float64(len(points)) / 8))

	for i, p := range points {
		h := plotHeight * float64(p.Value) / float64(ceiling)
		x := left + float64(i)*slot + slot*0.15
		chart.Bars = append(chart.Bars, Bar{
			X:         x,
			LabelX:    x + slot*0.35,
			Y:         chart.PlotBottom - h,
			W:         slot * 0.7,
			H:         h,
			Label:     p.Label,
			Value:     p.Value,
			ShowLabel: (len(points)-1-i)%labelEvery == 0,
		})
	}

	for step := range 5 {
		y := chart.PlotBottom - plotHeight*float64(step)/4
		chart.Gridlines = append(chart.Gridlines, Gridline{Y: y, TextY: y + 4, Value: ceiling * int64(step) / 4})
	}

	return chart
}

type Segment struct {
	Label   string
	Tone    string
	Value   int64
	Percent float64
	Dash    string
	Offset  string
}

const donutRadius = 15.915494309189533

func Donut(points []Point, tone func(string) string) []Segment {
	var total int64
	for _, p := range points {
		total += p.Value
	}
	if total == 0 {
		return nil
	}

	segments := make([]Segment, 0, len(points))
	offset := 25.0
	for _, p := range points {
		percent := 100 * float64(p.Value) / float64(total)
		segments = append(segments, Segment{
			Label:   p.Label,
			Tone:    tone(p.Label),
			Value:   p.Value,
			Percent: percent,
			Dash:    fmt.Sprintf("%.3f %.3f", percent, 100-percent),
			Offset:  fmt.Sprintf("%.3f", offset),
		})
		offset -= percent
	}

	return segments
}

func Radius() float64 {
	return donutRadius
}

func maxValue(points []Point) int64 {
	var top int64
	for _, p := range points {
		top = max(top, p.Value)
	}

	return top
}

func niceCeiling(v int64) int64 {
	if v <= 0 {
		return 1
	}

	magnitude := int64(math.Pow(10, math.Floor(math.Log10(float64(v)))))
	for _, step := range []int64{1, 2, 5, 10} {
		if step*magnitude >= v {
			return step * magnitude
		}
	}

	return 10 * magnitude
}
