package tourankicore_test

import (
	"bytes"
	"context"
	"encoding/json"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"strings"
	"testing"
	core "touranki-core"
	"touranki-core/internal/model"
	"touranki-core/internal/store"
)

const startRequest = `{"protocol":1,"game_id":"g-1","request_id":"start","action":{"type":"start"}}`

func TestExplicitStreamReplay(t *testing.T) {
	for _, seed := range []string{"0", "-7", "55", "-9223372036854775808", "9223372036854775807"} {
		t.Run(seed, func(t *testing.T) {
			run := func() []byte {
				c := newCore(t)
				res := handle(t, c, strings.Replace(createRequest, "12345", seed, 1))
				if !res.OK || res.Seq != 0 {
					t.Fatal(res.Error)
				}
				res = settleStart(t, c, handle(t, c, startRequest))
				if !res.OK {
					t.Fatal(res.Error)
				}
				res = handle(t, c, `{"protocol":1,"request_id":"dice","game_id":"g-1","from":"`+res.State.Turn.Player+`","action":{"type":"move","mode":"dice"}}`)
				if !res.OK {
					t.Fatal(res.Error)
				}
				data, err := json.Marshal(res)
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			if !bytes.Equal(run(), run()) {
				t.Fatal("replay diverged")
			}
		})
	}
}

func TestPrivateStreamNeverProjected(t *testing.T) {
	for _, seed := range []string{"", `,"seed":null`} {
		var log bytes.Buffer
		logger := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()), zapcore.AddSync(&log), zap.DebugLevel))
		st := store.NewMemory()
		c := core.New(core.Options{Logger: logger, Store: st})
		ctx := context.Background()
		var responses bytes.Buffer
		send := func(req string) {
			b, err := c.Handle(ctx, []byte(req))
			if err != nil {
				t.Fatal(err)
			}
			responses.Write(b)
		}
		send(strings.Replace(createRequest, `,"seed":12345`, seed, 1))
		if !strings.Contains(responses.String(), `"game_created"`) {
			t.Fatal("no creation event")
		}
		send(startRequest)
		load := func() *model.Game {
			g, err := st.Load(ctx, "g-1")
			if err != nil {
				t.Fatal(err)
			}
			return g
		}
		g := load()
		if g.RNG.Stream == "" || g.RNG.Calls == 0 {
			t.Fatal("missing private stream")
		}
		send(`{"protocol":1,"game_id":"g-1","request_id":"bad","from":"no","action":{"type":"move","mode":"dice"}}`)
		if after := load(); after.Seq != g.Seq || after.RNG != g.RNG {
			t.Fatal("failed action advanced game")
		}
		for _, phase := range []model.Phase{model.PhaseRunning, model.PhaseFinished} {
			g.Phase = phase
			if err := st.Save(ctx, g); err != nil {
				t.Fatal(err)
			}
			for _, viewer := range []string{"", "p-1", "observer"} {
				send(`{"protocol":1,"request_id":"sync","game_id":"g-1","action":{"type":"state","viewer":"` + viewer + `","since_seq":0}}`)
			}
		}
		for _, text := range []string{responses.String(), log.String()} {
			for _, private := range []string{`"seed":`, `"rng":`, `"stream":`, g.RNG.Stream, g.RNG.Algorithm} {
				if strings.Contains(text, private) {
					t.Fatal("private RNG data exposed")
				}
			}
		}
	}
}
