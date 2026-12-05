package icons

import "github.com/vivaui/viva/gfx"

// GitHubMark renders the GitHub circular Octocat silhouette in 24x24 space.
var GitHubMark = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  1.8,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Layers: []gfx.IconLayer{
		{
			Fill: gfx.Color{Red: 0.094, Green: 0.090, Blue: 0.102, Alpha: 1.0},
			Commands: []gfx.PathCommand{
				gfx.MoveTo(12.0, 2.0),
				gfx.CubicTo(17.5228, 2.0, 22.0, 6.4772, 22.0, 12.0),
				gfx.CubicTo(22.0, 17.5228, 17.5228, 22.0, 12.0, 22.0),
				gfx.CubicTo(6.4772, 22.0, 2.0, 17.5228, 2.0, 12.0),
				gfx.CubicTo(2.0, 6.4772, 6.4772, 2.0, 12.0, 2.0),
				gfx.ClosePath(),
			},
		},
		{
			Fill: gfx.Color{Red: 1.0, Green: 1.0, Blue: 1.0, Alpha: 1.0},
			Commands: []gfx.PathCommand{
				gfx.MoveTo(9.2, 21.5),
				gfx.LineTo(9.2, 18.2),
				gfx.CubicTo(6.5, 18.8, 5.9, 17.0, 5.9, 17.0),
				gfx.CubicTo(5.4, 15.9, 4.7, 15.6, 4.7, 15.6),
				gfx.CubicTo(3.8, 15.0, 4.8, 15.0, 4.8, 15.0),
				gfx.CubicTo(5.8, 15.1, 6.3, 16.0, 6.3, 16.0),
				gfx.CubicTo(7.2, 17.5, 8.6, 17.1, 9.3, 16.8),
				gfx.CubicTo(9.4, 16.1, 9.7, 15.6, 10.0, 15.3),
				gfx.CubicTo(7.8, 15.0, 5.5, 14.2, 5.5, 10.5),
				gfx.CubicTo(5.5, 9.4, 5.9, 8.5, 6.5, 7.8),
				gfx.CubicTo(6.4, 7.5, 6.0, 6.5, 6.6, 5.1),
				gfx.CubicTo(6.6, 5.1, 7.5, 4.8, 9.3, 6.1),
				gfx.CubicTo(10.1, 5.9, 11.1, 5.8, 12.0, 5.8),
				gfx.CubicTo(12.9, 5.8, 13.9, 5.9, 14.7, 6.1),
				gfx.CubicTo(16.5, 4.8, 17.4, 5.1, 17.4, 5.1),
				gfx.CubicTo(18.0, 6.5, 17.6, 7.5, 17.5, 7.8),
				gfx.CubicTo(18.1, 8.5, 18.5, 9.4, 18.5, 10.5),
				gfx.CubicTo(18.5, 14.2, 16.2, 15.0, 14.0, 15.3),
				gfx.CubicTo(14.4, 15.7, 14.8, 16.4, 14.8, 17.5),
				gfx.LineTo(14.8, 21.5),
				gfx.ClosePath(),
			},
		},
	},
}

// FeedbackMark renders an original two-layer indigo speech-bubble & annotation mark in 24x24 space.
var FeedbackMark = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Layers: []gfx.IconLayer{
		{
			Fill: gfx.Color{Red: 0.145, Green: 0.388, Blue: 0.922, Alpha: 1.0},
			Commands: []gfx.PathCommand{
				gfx.MoveTo(6.2, 3.5),
				gfx.LineTo(17.8, 3.5),
				gfx.CubicTo(19.8, 3.5, 21.2, 4.9, 21.2, 6.9),
				gfx.LineTo(21.2, 14.3),
				gfx.CubicTo(21.2, 16.3, 19.8, 17.7, 17.8, 17.7),
				gfx.LineTo(10.8, 17.7),
				gfx.LineTo(6.4, 21.0),
				gfx.CubicTo(5.6, 21.5, 4.8, 21.0, 4.8, 20.0),
				gfx.LineTo(4.8, 17.5),
				gfx.CubicTo(3.5, 16.9, 2.8, 15.7, 2.8, 14.3),
				gfx.LineTo(2.8, 6.9),
				gfx.CubicTo(2.8, 4.9, 4.2, 3.5, 6.2, 3.5),
				gfx.ClosePath(),
			},
		},
		{
			Fill: gfx.Color{Red: 1.0, Green: 1.0, Blue: 1.0, Alpha: 0.96},
			Commands: []gfx.PathCommand{
				// Top message bar
				gfx.MoveTo(7.2, 8.0),
				gfx.LineTo(16.8, 8.0),
				gfx.CubicTo(17.4, 8.0, 17.8, 8.4, 17.8, 9.0),
				gfx.CubicTo(17.8, 9.6, 17.4, 10.0, 16.8, 10.0),
				gfx.LineTo(7.2, 10.0),
				gfx.CubicTo(6.6, 10.0, 6.2, 9.6, 6.2, 9.0),
				gfx.CubicTo(6.2, 8.4, 6.6, 8.0, 7.2, 8.0),
				gfx.ClosePath(),
				// Second shorter bar
				gfx.MoveTo(7.2, 12.0),
				gfx.LineTo(13.2, 12.0),
				gfx.CubicTo(13.8, 12.0, 14.2, 12.4, 14.2, 13.0),
				gfx.CubicTo(14.2, 13.6, 13.8, 14.0, 13.2, 14.0),
				gfx.LineTo(7.2, 14.0),
				gfx.CubicTo(6.6, 14.0, 6.2, 13.6, 6.2, 13.0),
				gfx.CubicTo(6.2, 12.4, 6.6, 12.0, 7.2, 12.0),
				gfx.ClosePath(),
				// Accent dot on bottom-right
				gfx.MoveTo(16.6, 12.0),
				gfx.CubicTo(17.26, 12.0, 17.8, 12.54, 17.8, 13.2),
				gfx.CubicTo(17.8, 13.86, 17.26, 14.4, 16.6, 14.4),
				gfx.CubicTo(15.94, 14.4, 15.4, 13.86, 15.4, 13.2),
				gfx.CubicTo(15.4, 12.54, 15.94, 12.0, 16.6, 12.0),
				gfx.ClosePath(),
			},
		},
	},
}

// VivaMark renders the crimson Viva geometric V emblem in 24x24 space.
var VivaMark = gfx.Icon{
	ViewBox: 24.0,
	Stroke:  2.0,
	Cap:     gfx.CapRound,
	Join:    gfx.JoinRound,
	Layers: []gfx.IconLayer{
		{
			Fill: gfx.Color{Red: 0.863, Green: 0.165, Blue: 0.243, Alpha: 1.0},
			Commands: []gfx.PathCommand{
				gfx.MoveTo(3.4, 5.4),
				gfx.CubicTo(4.4, 3.8, 7.2, 4.0, 8.8, 6.2),
				gfx.LineTo(12.0, 11.2),
				gfx.LineTo(15.2, 6.2),
				gfx.CubicTo(16.8, 4.0, 19.6, 3.8, 20.6, 5.4),
				gfx.CubicTo(21.4, 6.8, 20.8, 8.8, 19.4, 10.9),
				gfx.LineTo(13.3, 19.4),
				gfx.CubicTo(12.6, 20.3, 11.4, 20.3, 10.7, 19.4),
				gfx.LineTo(4.6, 10.9),
				gfx.CubicTo(3.2, 8.8, 2.6, 6.8, 3.4, 5.4),
				gfx.ClosePath(),
			},
		},
		{
			Fill: gfx.Color{Red: 1.0, Green: 1.0, Blue: 1.0, Alpha: 0.92},
			Commands: []gfx.PathCommand{
				gfx.MoveTo(9.2, 9.6),
				gfx.LineTo(12.0, 14.2),
				gfx.LineTo(14.8, 9.6),
				gfx.LineTo(12.0, 11.1),
				gfx.ClosePath(),
			},
		},
	},
}
