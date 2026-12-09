package cabinet

import (
	"image"
	"image/color"

	"github.com/darkuni/gryruss-plus-plus-port/internal/achieve"
	"github.com/darkuni/gryruss-plus-plus-port/internal/stats"
	"github.com/darkuni/gryruss-plus-plus-port/internal/video"
)

// Achievement is one of the game's achievements (see achievements.go).
type Achievement = achieve.Def

// AchievementGame is the game's key in the shared progress file.
const AchievementGame = achievementGame

// Achievements is the game's achievement list, for front ends.
func Achievements() []Achievement { return append([]Achievement(nil), achievementList...) }

// updateAchievements runs once per frame, after the board and the stats.
func (a *Cabinet) updateAchievements() {
	ok, why := a.stockDIPs()
	a.ach.SetEligible(ok, why)
	if a.tr.Active {
		a.checkAchievements()
	} else {
		a.run = achRun{}
	}
	a.ach.Frame()
}

var colAchDim = color.RGBA{110, 110, 140, 255}

// drawAchievements adds the unlock pop-up to the picture and, between
// games, why achievements are off (at the foot of the play field).
func (a *Cabinet) drawAchievements(img *image.RGBA, x0 int) {
	if s := a.ach.Status(); s != "" && !a.tr.Active {
		w := stats.TextWidth(s, 1)
		stats.DrawText(img, x0+(video.ScreenW-w)/2, img.Bounds().Dy()-8, s, colAchDim, 1)
	}
	a.ach.DrawToast(img, x0, video.ScreenW)
}
