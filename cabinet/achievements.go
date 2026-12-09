package cabinet

import (
	"github.com/darkuni/gryruss-plus-plus-port/internal/achieve"
	"github.com/darkuni/gryruss-plus-plus-port/internal/board"
	"github.com/darkuni/gryruss-plus-plus-port/internal/stats"
)

// Gyruss's achievements are the RetroAchievements arcade set (23
// achievements, 342 points, by KloggMonkey), which plays on the default DIP
// switches: the same titles, descriptions, points and order.
const achievementGame = "gyruss"

var achievementList = []achieve.Def{
	{ID: 1, Title: "Firepower", Desc: "Get the twin shot", Points: 2},
	{ID: 2, Title: "Satellite Sweep", Desc: "Destroy a 3 satellite group (no orb)", Points: 5},
	{ID: 3, Title: "Hot Shot", Desc: "Clear an incoming formation", Points: 5},
	{ID: 4, Title: "Hot Shot Part Duex", Desc: "Clear 2 incoming formations in a stage", Points: 10},
	{ID: 5, Title: "Hot Shot Part Duex +1", Desc: "Clear 3 incoming formations in a stage", Points: 10},
	{ID: 6, Title: "Hot Shot Part Duex Duex", Desc: "Clear 4 incoming formations in a stage", Points: 25},
	{ID: 7, Title: "Gyruss Ace", Desc: "Clear all 5 incoming formations in a stage", Points: 50},
	{ID: 8, Title: "Space Armada", Desc: "Stockpile 4 reserve ships", Points: 10},
	{ID: 9, Title: "The Outermost Planet", Desc: "Reach Neptune", Points: 5, Kind: "progression"},
	{ID: 10, Title: "Perfect Neptune", Desc: "Get the 10,000 bonus on the Neptune chance stage", Points: 10},
	{ID: 11, Title: "Warp to where?", Desc: "Reach Uranus", Points: 5, Kind: "progression"},
	{ID: 12, Title: "Perfect Uranus", Desc: "Get the 10,000 bonus on the Uranus chance stage", Points: 10},
	{ID: 13, Title: "Check out the rings", Desc: "Reach Saturn", Points: 10, Kind: "progression"},
	{ID: 14, Title: "Perfect Saturn", Desc: "Get the 10,000 bonus on the Saturn chance stage", Points: 10},
	{ID: 15, Title: "Catch the Red Eye", Desc: "Reach Jupiter", Points: 10, Kind: "progression"},
	{ID: 16, Title: "Perfect Jupiter", Desc: "Get the 10,000 bonus on the Jupiter chance stage", Points: 25},
	{ID: 17, Title: "Get your ass to Mars", Desc: "Reach Mars", Points: 10, Kind: "progression"},
	{ID: 18, Title: "Perfect Mars", Desc: "Get the 10,000 bonus on the Mars chance stage", Points: 25},
	{ID: 19, Title: "Welcome to Earth", Desc: "Reach Earth", Points: 25, Kind: "progression"},
	{ID: 20, Title: "Perfect Earth", Desc: "Get the 10,000 bonus on the Earth chance stage", Points: 25},
	{ID: 21, Title: "Voyager II", Desc: "Reach stage 25", Points: 25, Kind: "win"},
	{ID: 22, Title: "Points!", Desc: "Score 75,000", Points: 5},
	{ID: 23, Title: "More Points!", Desc: "Score 150,000", Points: 25},
}

// Main CPU RAM (0x9000), at the set's code-note addresses (theirs, less
// 0x1005).
const (
	gyMidType   = 0x089 // the middle satellite: 0x09 0x28 is the twin shot orb
	gyEnemies   = 0x22e // enemy ships on screen
	gyTwinShot  = 0x30e // 1 with the twin shot
	gyFormBonus = 0x35d // the formation clear bonus, set when one is cleared
	gyReserve   = 0x600 // reserve ships
	gyStage     = 0x60b // stage - 1; back to 0 after stage 24
	gySatShot   = 0x610 // satellites shot in the current group
	gyScore     = 0x663 // 3 bytes BCD, low first
)

type achRun struct {
	started  bool
	stage    byte
	forms    int  // formations cleared this stage
	form     byte // the formation bonus last frame
	sat      byte
	orb      bool // the current satellite group carries the orb
	chanceAt int  // stage of the chance stage running (0: none)
	hits0    int  // chance hits when it began
}

// stockDIPs: lives, bonus and difficulty at the factory setting (coinage,
// cabinet and demo sounds don't change the game).
func (a *Cabinet) stockDIPs() (bool, string) {
	if a.b.DSW2&0x7b != board.DefaultDSW2&0x7b {
		return false, "ACHIEVEMENTS NEED FACTORY DIP SWITCHES"
	}
	return true, ""
}

func (a *Cabinet) checkAchievements() {
	if a.tr.Cur != 0 { // the set is player 1's
		return
	}
	m := a.b.MainRAM[:]
	run := &a.run
	if !run.started {
		*run = achRun{started: true, stage: m[gyStage], form: m[gyFormBonus], sat: m[gySatShot]}
	}
	if m[gyTwinShot] == 1 {
		a.ach.Unlock(1)
	}
	if m[gyReserve] >= 4 {
		a.ach.Unlock(8)
	}

	// satellites: a group of three, shot down, without the orb in it
	if m[gyMidType] == 0x09 && m[gyMidType+1] == 0x28 || m[gyMidType] == 0x28 && m[gyMidType+1] == 0x09 {
		run.orb = true
	}
	if s := m[gySatShot]; s != run.sat {
		if s == 3 && !run.orb {
			a.ach.Unlock(2)
		}
		if s == 0 {
			run.orb = false
		}
		run.sat = s
	}

	// formations cleared in this stage
	if f := m[gyFormBonus]; f != run.form {
		if f != 0 && !stats.InChance(int(m[gyStage])+1) {
			run.forms++
			for k := 1; k <= 5 && k <= run.forms; k++ {
				a.ach.Unlock(2 + k)
			}
		}
		run.form = f
	}

	// stages, planets and their chance stages
	if s := m[gyStage]; s != run.stage {
		prev := int(run.stage) + 1
		if s == 0 && run.stage == 23 {
			a.ach.Unlock(21)
		}
		// a chance stage just ended: all 40 hit pays the 10,000 bonus
		if stats.InChance(prev) && a.tr.GameP[0].ChanceHits-run.hits0 >= stats.ChanceEnemies {
			pl, _ := stats.Place(prev)
			a.ach.Unlock(10 + 2*pl)
		}
		st := int(s) + 1
		if stats.InChance(st) {
			pl, _ := stats.Place(st)
			a.ach.Unlock(9 + 2*pl)
			run.hits0 = a.tr.GameP[0].ChanceHits
		}
		run.stage, run.forms = s, 0
	}

	score := 0
	for i := 2; i >= 0; i-- {
		v := int(m[gyScore+i])
		score = score*100 + (v>>4)*10 + v&15
	}
	switch {
	case score >= 150000:
		a.ach.Unlock(23)
		fallthrough
	case score >= 75000:
		a.ach.Unlock(22)
	}
}
