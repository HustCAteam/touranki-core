import assert from "node:assert/strict";
import test from "node:test";
import { createDemo, applyDemoCommand, projectDemo, chooseDemoBotCommand, advanceDemoBots } from "./demo.ts";
import type { DemoCommand } from "@hustcateam/protocol";

test("100 seeded four-player games finish, are deterministic and do not mutate input", () => {
  for (let seed = 1; seed <= 100; seed++) {
    const initial = createDemo(`game-${seed}`, seed);
    const snapshot = JSON.stringify(initial);
    let state = initial;
    for (let step = 0; !state.outcome; step++) {
      assert.ok(step < 350);
      const actor = state.game.turn.activePlayerId;
      const command = chooseDemoBotCommand(projectDemo(state, actor));
      const next = applyDemoCommand(state, actor, command);
      assert.deepEqual(next, applyDemoCommand(state, actor, command));
      assert.equal(next.game.revision, state.game.revision + 1);
      state = next;
    }
    assert.equal(JSON.stringify(initial), snapshot);
    assert.ok(state.game.turn.number <= 48);
    assert.deepEqual(projectDemo(state, "p0").actions, []);
    assert.ok(projectDemo(state, "p0").players.every(p => p.team !== null));
  }
});

test("observer whitelist hides RNG, identities, hands and private source-only intel", () => {
  let state = createDemo("privacy", 77);
  const publicView = projectDemo(state, null);
  assert.ok(publicView.players.every(p => p.team === null));
  assert.deepEqual(publicView.hand, []);
  assert.deepEqual(publicView.actions, []);
  assert.equal(projectDemo(state, "p0").players.filter(p => p.team !== null).length, 1);
  state = { ...state, game: { ...state.game, turn: { ...state.game.turn, phase: "attack" } } };
  state = applyDemoCommand(state, "p0", { type: "card", card: "insight", targetId: "p1" });
  assert.equal(projectDemo(state, "p0").players[1]!.team, state.secrets.p1!.team);
  for (const viewer of [null, "p1", "p2", "p3"]) {
    const view = projectDemo(state, viewer);
    assert.equal(view.log.some(l => l.private), false);
    assert.equal(JSON.stringify(view).includes('"rng"'), false);
    assert.equal(JSON.stringify(view).includes('"secrets"'), false);
    assert.equal(JSON.stringify(view).includes('"intel"'), false);
    assert.equal(view.players[0]!.team, null);
  }
  const view = projectDemo(state, "p0"); view.hand.length = 0;
  assert.equal(state.secrets.p0!.hand.length, 2);
});

test("illegal actor, phase, repeated card, target and post-victory commands fail", () => {
  const initial = createDemo("rules", 1);
  assert.throws(() => applyDemoCommand(initial, "p1", { type: "roll" }));
  assert.throws(() => applyDemoCommand(initial, "p0", { type: "attack", targetId: "p1" }));
  const attack = { ...initial, game: { ...initial.game, turn: { ...initial.game.turn, phase: "attack" as const } } };
  assert.throws(() => applyDemoCommand(attack, "p0", { type: "attack", targetId: "p0" }));
  assert.throws(() => applyDemoCommand(attack, "p0", { type: "attack", targetId: "p2" }));
  const used = applyDemoCommand(attack, "p0", { type: "card", card: "strike", targetId: "p1" });
  assert.throws(() => applyDemoCommand(used, "p0", { type: "card", card: "insight", targetId: "p1" }));
  assert.equal(used.game.players[1]!.damage, 2);
  const won = { ...attack, outcome: { winner: "dawn" as const, reason: "test" } };
  assert.throws(() => applyDemoCommand(won, "p0", { type: "end" }));
});

test("bots return control to human or settle the game after human defeat", () => {
  let state = createDemo("bots", 42);
  for (let i = 0; i < 200 && !state.outcome; i++) {
    assert.equal(state.game.turn.activePlayerId, "p0");
    const c = chooseDemoBotCommand(projectDemo(state, "p0"));
    state = advanceDemoBots(applyDemoCommand(state, "p0", c));
  }
  assert.ok(state.outcome);
});

test("timeout scores health and resolves ties; death reveals identity and eliminates a team", () => {
  let state = createDemo("timeout", 5);
  state = { ...state, game: { ...state.game, turn: { ...state.game.turn, number: 48, phase: "attack" } } };
  assert.equal(applyDemoCommand(state, "p0", { type: "end" }).outcome?.winner, "draw");
  const enemy = state.game.players.filter(p => state.secrets[p.id]!.team !== state.secrets.p0!.team);
  state = { ...state, game: { ...state.game, players: state.game.players.map(p => {
    if (p.id === enemy[0]!.id) return { ...p, damage: 10, alive: false, revealed: true, locationId: null };
    if (p.id === enemy[1]!.id) return { ...p, damage: 8 };
    return p;
  }) } };
  const won = applyDemoCommand(state, "p0", { type: "card", card: "strike", targetId: enemy[1]!.id });
  assert.equal(won.outcome?.winner, state.secrets.p0!.team);
});
