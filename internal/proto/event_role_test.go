package proto_test

import (
	"encoding/json"
	"strings"
	"testing"

	"touranki-core/internal/model"
	"touranki-core/internal/proto"
)

// TestBuildEvents_PrivateRevealCarriesRole 验收「南无三」在协议层把角色 id 交付出去。
//
// 背景：南无三只把角色卡交给递卡者（收卡者不会变成公开状态），因此它唯一的交付途径就是这条
// 私有 revealed 事件。模型层早就有 Data.Role，但协议 DTO 曾漏掉该字段 —— 投影时被静默丢弃，
// 前端拿到的是一条空事件，整张卡对协议消费方等于没有效果。
func TestBuildEvents_PrivateRevealCarriesRole(t *testing.T) {
	g := &model.Game{Seq: 7}
	g.Events = []model.Event{{
		Seq:        7,
		Type:       model.EventRevealed,
		Visibility: model.VisibilityPrivate,
		To:         []string{"p-1", "p-2"},
		Data:       model.EventData{Player: "p-2", Role: "remilia"},
	}}

	events := proto.BuildEvents(g, 0, proto.EventsAll)
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	if events[0].Data.Role != "remilia" {
		t.Fatalf("data.role = %q, want remilia（私有 revealed 必须带角色 id）", events[0].Data.Role)
	}

	encoded, err := json.Marshal(events[0])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(encoded), `"role":"remilia"`) {
		t.Errorf("序列化结果里没有 role：%s", encoded)
	}
}
