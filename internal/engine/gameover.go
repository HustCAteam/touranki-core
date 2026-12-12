package engine

import (
	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

// stepWinCheck 处理胜负检查帧：有玩家达成胜利条件时结束对局。
//
// 注意事项：这里按「非终局检查点」求值；Finish 再以终局检查点补算只在游戏结束时
// 成立的个人条件。野次马达标时，最终胜者与原因都以个人胜利为准。
func (r *runner) stepWinCheck() (frameStatus, error) {
	r.popFrame()
	if r.game.Phase != model.PhaseRunning {
		return frameBusy, nil
	}
	outcome, ok := rules.Evaluate(r.game, r.engine.content.Roles, false)
	if ok {
		return frameBusy, r.Finish(outcome.Reason)
	}
	for _, p := range r.game.Players {
		if p.Alive {
			return frameBusy, nil
		}
	}
	// 少人数困难局可能有阵营缺席。仍让 Finish 检查终局个人条件，不能把空桌留在进行中。
	return frameBusy, r.Finish(model.ReasonNoSurvivors)
}

// judgeMode 报告本局是否有审判员（困难 / Lunatic：死亡的玩家成为审判员，规则 §三）。
func (r *runner) judgeMode() bool {
	switch r.game.Ruleset.Mode {
	case model.ModeHard, model.ModeLunatic:
		return true
	}
	return false
}
