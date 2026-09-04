import assert from "node:assert/strict";
import test from "node:test";

import {
  EngineError,
  createGame,
  createRng,
  deserializeGameState,
  reduceGame,
  rollDiePair,
  serializeGameState,
  type EngineRules,
  type GameState,
  type PlayerState,
} from "./index.ts";

const LOCATIONS = [
  { id: "location.one", slotId: "slot_a1" },
  { id: "location.two", slotId: "slot_a2" },
  { id: "location.three", slotId: "slot_b1" },
] as const;

const RULES: EngineRules = {
  movementDice: [6, 4],
  attackDice: [6, 4],
  unrestrictedMovementTotal: 7,
  movementSlotByTotal: {
    2: "slot_a1",
    3: "slot_a1",
    4: "slot_a2",
    5: "slot_a2",
    6: "slot_b1",
    8: "slot_a1",
    9: "slot_a2",
    10: "slot_b1",
  },
  attackRangeSlots: [
    ["slot_a1", "slot_a2"],
    ["slot_b1"],
  ],
};

function player(
  id: string,
  locationId: string | null,
  overrides: Partial<PlayerState> = {},
): PlayerState {
  return {
    id,
    character: { id: `character.${id}`, hp: 3 },
    damage: 0,
    alive: true,
    revealed: false,
    locationId,
    equipmentIds: [],
    ...overrides,
  };
}

function game(seed = 1, firstLocation = "location.one"): GameState {
  return createGame({
    gameId: "game.test",
    seed,
    activePlayerId: "player.one",
    locations: LOCATIONS,
    players: [
      player("player.one", firstLocation),
      player("player.two", "location.two"),
      player("player.three", "location.three"),
    ],
  });
}

test("seeded die stream has a stable serialized algorithm", () => {
  const rolled = rollDiePair(createRng(1), [6, 4]);
  assert.deepEqual(rolled, {
    value: { first: 2, second: 2, total: 4 },
    rng: { algorithm: "mulberry32-v1", state: 3663131627 },
  });
});

test("same state and command produce the same transition without mutation", () => {
  const initial = game(1);
  const snapshot = structuredClone(initial);
  const first = reduceGame(initial, { type: "roll_movement" }, RULES);
  const second = reduceGame(initial, { type: "roll_movement" }, RULES);

  assert.deepEqual(first, second);
  assert.deepEqual(initial, snapshot);
  assert.equal(first.state.revision, 1);
  assert.equal(first.state.turn.phase, "location_action");
  assert.equal(first.state.players[0]?.locationId, "location.two");
});

test("a current-location result rerolls on the same deterministic stream", () => {
  const result = reduceGame(
    game(1, "location.two"),
    { type: "roll_movement" },
    RULES,
  );
  const rolls = result.events.filter((event) => event.type === "movement_rolled");

  assert.equal(rolls.length, 2);
  assert.deepEqual(rolls.map((event) => event.roll.total), [4, 8]);
  assert.equal(result.state.players[0]?.locationId, "location.one");
});

test("a total of seven creates an explicit choice before phase advancement", () => {
  const rolled = reduceGame(game(0), { type: "roll_movement" }, RULES);

  assert.equal(rolled.state.turn.phase, "movement");
  assert.deepEqual(rolled.state.pendingMovement?.allowedLocationIds, [
    "location.two",
    "location.three",
  ]);
  assert.throws(
    () => reduceGame(rolled.state, { type: "roll_movement" }, RULES),
    hasCode("MOVEMENT_CHOICE_REQUIRED"),
  );

  const chosen = reduceGame(
    rolled.state,
    { type: "choose_movement_destination", locationId: "location.three" },
    RULES,
  );
  assert.equal(chosen.state.turn.phase, "location_action");
  assert.equal(chosen.state.pendingMovement, null);
  assert.equal(chosen.state.players[0]?.locationId, "location.three");
});

test("phase transitions reject out-of-order commands", () => {
  const initial = game();
  assert.throws(
    () => reduceGame(initial, { type: "skip_attack" }, RULES),
    hasCode("ILLEGAL_PHASE"),
  );

  const moved = reduceGame(initial, { type: "roll_movement" }, RULES).state;
  const attack = reduceGame(moved, { type: "skip_location_action" }, RULES).state;
  const victory = reduceGame(attack, { type: "skip_attack" }, RULES).state;
  const ended = reduceGame(
    victory,
    { type: "complete_victory_check" },
    RULES,
  ).state;
  const next = reduceGame(ended, { type: "end_turn" }, RULES).state;

  assert.equal(next.turn.phase, "movement");
  assert.equal(next.turn.number, 2);
  assert.equal(next.turn.activePlayerId, "player.two");
});

test("attack applies accumulated damage and the death skeleton", () => {
  const initial = game(2);
  const attacking: GameState = {
    ...initial,
    turn: { ...initial.turn, phase: "attack" },
  };
  const result = reduceGame(
    attacking,
    { type: "roll_attack", targetPlayerId: "player.two" },
    RULES,
  );
  const target = result.state.players[1];

  assert.equal(result.state.turn.phase, "victory_check");
  assert.equal(target?.damage, 3);
  assert.equal(target?.alive, false);
  assert.equal(target?.revealed, true);
  assert.equal(target?.locationId, null);
  assert.ok(result.events.some((event) => event.type === "player_died"));
});

test("dead players are skipped when the next turn starts", () => {
  const initial = game(2);
  const attacking: GameState = {
    ...initial,
    turn: { ...initial.turn, phase: "attack" },
  };
  const afterAttack = reduceGame(
    attacking,
    { type: "roll_attack", targetPlayerId: "player.two" },
    RULES,
  ).state;
  const checked = reduceGame(
    afterAttack,
    { type: "complete_victory_check" },
    RULES,
  ).state;
  const next = reduceGame(checked, { type: "end_turn" }, RULES).state;

  assert.equal(next.turn.activePlayerId, "player.three");
  assert.equal(next.turn.number, 2);
  assert.equal(next.turn.phase, "movement");
});

test("attack rejects self, dead, and out-of-range targets", () => {
  const initial = game(2);
  const attacking: GameState = {
    ...initial,
    turn: { ...initial.turn, phase: "attack" },
  };
  for (const targetPlayerId of ["player.one", "player.three", "missing"]) {
    assert.throws(
      () => reduceGame(attacking, { type: "roll_attack", targetPlayerId }, RULES),
      hasCode("ILLEGAL_TARGET"),
    );
  }
});

test("GameState survives validated JSON round trips", () => {
  const pending = reduceGame(
    game(0),
    { type: "roll_movement" },
    RULES,
  ).state;
  const restored = deserializeGameState(serializeGameState(pending));

  assert.deepEqual(restored, pending);
  assert.throws(
    () => deserializeGameState('{"schemaVersion":2}'),
    /not a valid GameState v1/,
  );
  const invalidActivePlayer = JSON.stringify({
    ...pending,
    turn: { ...pending.turn, activePlayerId: "missing" },
  });
  assert.throws(
    () => deserializeGameState(invalidActivePlayer),
    /not a valid GameState v1/,
  );
});

test("incomplete historical movement mappings fail instead of receiving defaults", () => {
  const incomplete: EngineRules = {
    ...RULES,
    movementSlotByTotal: { 2: "slot_a1" },
  };
  assert.throws(
    () => reduceGame(game(), { type: "roll_movement" }, incomplete),
    hasCode("INVALID_RULES"),
  );
});

function hasCode(code: EngineError["code"]): (error: unknown) => boolean {
  return (error) => error instanceof EngineError && error.code === code;
}
