package engine

import (
	"touranki-core/internal/model"
	"touranki-core/internal/rules"
)

// stepWinCheck 处理胜负检查帧：有玩家达成胜利条件时结束对局。
//
// 注意事项：这里按「非终局检查点」求值；一旦有人获胜，Finish 会用终局检查点再求一次，
// 把只在游戏结束时才成立的条件（琪露诺存活、神奈子的所在场所）合并进同一批胜者（歧义 8）。
func (r *runner) stepWinCheck() (frameStatus, error) {
	r.popFrame()
	if r.game.Phase != model.PhaseRunning {
		return frameBusy, nil
	}
	outcome, ok := rules.Evaluate(r.game, r.engine.content.Roles, false)
	if !ok {
		return frameBusy, nil
	}
	return frameBusy, r.Finish(outcome.Reason)
}

// judgeMode 报告本局是否有审判员（困难 / Lunatic：死亡的玩家成为审判员，规则 §三）。
func (r *runner) judgeMode() bool {
	switch r.game.Ruleset.Mode {
	case model.ModeHard, model.ModeLunatic:
		return true
	}
	return false
}
