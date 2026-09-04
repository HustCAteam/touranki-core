import type {
  DomainEvent,
  EngineRules,
  GameCommand,
  GameId,
  GameState,
  LocationId,
  Phase,
  PlayerId,
  PlayerState,
  Transition,
} from "./model.ts";
import { createRng, rollDiePair } from "./rng.ts";

export type EngineErrorCode =
  | "INVALID_SETUP"
  | "INVALID_RULES"
  | "ILLEGAL_PHASE"
  | "MOVEMENT_CHOICE_REQUIRED"
  | "NO_MOVEMENT_CHOICE_PENDING"
  | "ILLEGAL_LOCATION"
  | "ILLEGAL_TARGET"
  | "NO_LIVING_PLAYER";

export class EngineError extends Error {
  constructor(
    readonly code: EngineErrorCode,
    message: string,
  ) {
    super(message);
    this.name = "EngineError";
  }
}

export interface CreateGameInput {
  readonly gameId: GameId;
  readonly seed: number;
  readonly activePlayerId: PlayerId;
  readonly players: readonly PlayerState[];
  readonly locations: GameState["locations"];
  readonly decks?: GameState["decks"];
}

export function createGame(input: CreateGameInput): GameState {
  if (input.players.length === 0) {
    invalidSetup("At least one player is required");
  }
  assertUnique(input.players.map((player) => player.id), "player id");
  assertUnique(input.locations.map((location) => location.id), "location id");
  const locationIds = new Set(input.locations.map((location) => location.id));
  for (const player of input.players) {
    if (!Number.isInteger(player.character.hp) || player.character.hp <= 0) {
      invalidSetup(`Player ${player.id} must have a positive integer hp`);
    }
    if (!Number.isInteger(player.damage) || player.damage < 0) {
      invalidSetup(`Player ${player.id} must have non-negative integer damage`);
    }
    if (player.alive !== (player.damage < player.character.hp)) {
      invalidSetup(`Player ${player.id} has inconsistent damage/alive state`);
    }
    if (
      player.alive &&
      (player.locationId === null || !locationIds.has(player.locationId))
    ) {
      invalidSetup(`Living player ${player.id} must occupy a known location`);
    }
    if (!player.alive && player.locationId !== null) {
      invalidSetup(`Dead player ${player.id} must be removed from the board`);
    }
  }

  const active = input.players.find((player) => player.id === input.activePlayerId);
  if (active === undefined || !active.alive) {
    invalidSetup("The active player must exist and be alive");
  }

  return {
    schemaVersion: 1,
    gameId: input.gameId,
    revision: 0,
    rng: createRng(input.seed),
    turn: {
      number: 1,
      activePlayerId: input.activePlayerId,
      phase: "movement",
    },
    players: input.players.map(copyPlayer),
    locations: input.locations.map((location) => ({ ...location })),
    decks: (input.decks ?? []).map((deck) => ({
      ...deck,
      drawPile: [...deck.drawPile],
      discardPile: [...deck.discardPile],
    })),
    pendingMovement: null,
  };
}

export function reduceGame(
  state: GameState,
  command: GameCommand,
  rules: EngineRules,
): Transition {
  assertRules(rules, state.locations);
  switch (command.type) {
    case "roll_movement":
      return rollMovement(state, rules);
    case "choose_movement_destination":
      return chooseMovement(state, command.locationId);
    case "skip_location_action":
      return changePhase(state, "location_action", "attack");
    case "roll_attack":
      return rollAttack(state, command.targetPlayerId, rules);
    case "skip_attack":
      return changePhase(state, "attack", "victory_check");
    case "complete_victory_check":
      return changePhase(state, "victory_check", "turn_end");
    case "end_turn":
      return endTurn(state);
  }
}

function rollMovement(state: GameState, rules: EngineRules): Transition {
  requirePhase(state, "movement");
  if (state.pendingMovement !== null) {
    throw new EngineError(
      "MOVEMENT_CHOICE_REQUIRED",
      "Resolve the pending movement choice first",
    );
  }
  const player = activePlayer(state);
  const from = requireLocation(player);
  let rng = state.rng;
  const events: DomainEvent[] = [];

  while (true) {
    const rolled = rollDiePair(rng, rules.movementDice);
    rng = rolled.rng;
    events.push({
      type: "movement_rolled",
      playerId: player.id,
      roll: rolled.value,
    });

    if (rolled.value.total === rules.unrestrictedMovementTotal) {
      const allowedLocationIds = state.locations
        .map((location) => location.id)
        .filter((locationId) => locationId !== from);
      if (allowedLocationIds.length === 0) {
        throw new EngineError(
          "INVALID_RULES",
          "Unrestricted movement needs another location",
        );
      }
      events.push({
        type: "movement_choice_required",
        playerId: player.id,
        allowedLocationIds,
      });
      return accepted(
        state,
        {
          rng,
          pendingMovement: { roll: rolled.value, allowedLocationIds },
        },
        events,
      );
    }

    const destinationSlot = rules.movementSlotByTotal[rolled.value.total];
    const destination = state.locations.find(
      (location) => location.slotId === destinationSlot,
    )?.id;
    if (destinationSlot === undefined || destination === undefined) {
      throw new EngineError(
        "INVALID_RULES",
        `No movement slot configured for total ${rolled.value.total}`,
      );
    }
    if (destination === from) {
      continue;
    }
    events.push(
      {
        type: "player_moved",
        playerId: player.id,
        from,
        to: destination,
      },
      { type: "phase_changed", from: "movement", to: "location_action" },
    );
    return accepted(
      state,
      {
        rng,
        players: replacePlayer(state.players, player.id, {
          ...player,
          locationId: destination,
        }),
        turn: { ...state.turn, phase: "location_action" },
      },
      events,
    );
  }
}

function chooseMovement(state: GameState, locationId: LocationId): Transition {
  requirePhase(state, "movement");
  const pending = state.pendingMovement;
  if (pending === null) {
    throw new EngineError(
      "NO_MOVEMENT_CHOICE_PENDING",
      "No movement choice is pending",
    );
  }
  if (!pending.allowedLocationIds.includes(locationId)) {
    throw new EngineError(
      "ILLEGAL_LOCATION",
      `Location ${locationId} is not an allowed destination`,
    );
  }
  const player = activePlayer(state);
  const from = requireLocation(player);
  return accepted(
    state,
    {
      pendingMovement: null,
      players: replacePlayer(state.players, player.id, {
        ...player,
        locationId,
      }),
      turn: { ...state.turn, phase: "location_action" },
    },
    [
      { type: "player_moved", playerId: player.id, from, to: locationId },
      { type: "phase_changed", from: "movement", to: "location_action" },
    ],
  );
}

function rollAttack(
  state: GameState,
  targetPlayerId: PlayerId,
  rules: EngineRules,
): Transition {
  requirePhase(state, "attack");
  const attacker = activePlayer(state);
  const target = state.players.find((player) => player.id === targetPlayerId);
  if (
    target === undefined ||
    !target.alive ||
    target.id === attacker.id ||
    !inSameAttackRange(state, attacker, target, rules)
  ) {
    throw new EngineError(
      "ILLEGAL_TARGET",
      `Player ${targetPlayerId} is not a legal attack target`,
    );
  }

  const rolled = rollDiePair(state.rng, rules.attackDice);
  const damage = Math.abs(rolled.value.first - rolled.value.second);
  const totalDamage = target.damage + damage;
  const died = totalDamage >= target.character.hp;
  const updatedTarget: PlayerState = {
    ...target,
    damage: totalDamage,
    alive: !died,
    revealed: died ? true : target.revealed,
    locationId: died ? null : target.locationId,
  };
  const events: DomainEvent[] = [
    {
      type: "attack_rolled",
      attackerId: attacker.id,
      targetPlayerId,
      roll: rolled.value,
      damage,
    },
    {
      type: "damage_applied",
      playerId: targetPlayerId,
      amount: damage,
      totalDamage,
    },
  ];
  if (died) {
    events.push({ type: "player_died", playerId: targetPlayerId });
  }
  events.push({
    type: "phase_changed",
    from: "attack",
    to: "victory_check",
  });
  return accepted(
    state,
    {
      rng: rolled.rng,
      players: replacePlayer(state.players, targetPlayerId, updatedTarget),
      turn: { ...state.turn, phase: "victory_check" },
    },
    events,
  );
}

function endTurn(state: GameState): Transition {
  requirePhase(state, "turn_end");
  const currentIndex = state.players.findIndex(
    (player) => player.id === state.turn.activePlayerId,
  );
  for (let offset = 1; offset <= state.players.length; offset += 1) {
    const candidate = state.players[(currentIndex + offset) % state.players.length];
    if (candidate?.alive) {
      const number = state.turn.number + 1;
      return accepted(
        state,
        {
          pendingMovement: null,
          turn: {
            number,
            activePlayerId: candidate.id,
            phase: "movement",
          },
        },
        [
          { type: "phase_changed", from: "turn_end", to: "movement" },
          { type: "turn_started", number, playerId: candidate.id },
        ],
      );
    }
  }
  throw new EngineError(
    "NO_LIVING_PLAYER",
    "Cannot start a turn without a living player",
  );
}

function changePhase(state: GameState, from: Phase, to: Phase): Transition {
  requirePhase(state, from);
  return accepted(
    state,
    { turn: { ...state.turn, phase: to } },
    [{ type: "phase_changed", from, to }],
  );
}

function accepted(
  state: GameState,
  changes: Partial<
    Omit<GameState, "schemaVersion" | "gameId" | "revision">
  >,
  events: readonly DomainEvent[],
): Transition {
  return {
    state: { ...state, ...changes, revision: state.revision + 1 },
    events,
  };
}

function activePlayer(state: GameState): PlayerState {
  const player = state.players.find(
    (candidate) => candidate.id === state.turn.activePlayerId,
  );
  if (player === undefined || !player.alive) {
    throw new EngineError("INVALID_SETUP", "Active player is missing or dead");
  }
  return player;
}

function requireLocation(player: PlayerState): LocationId {
  if (player.locationId === null) {
    throw new EngineError(
      "INVALID_SETUP",
      `Living player ${player.id} has no location`,
    );
  }
  return player.locationId;
}

function requirePhase(state: GameState, expected: Phase): void {
  if (state.turn.phase !== expected) {
    throw new EngineError(
      "ILLEGAL_PHASE",
      `Command requires ${expected}, current phase is ${state.turn.phase}`,
    );
  }
}

function inSameAttackRange(
  state: GameState,
  attacker: PlayerState,
  target: PlayerState,
  rules: EngineRules,
): boolean {
  const attackerSlot = slotForLocation(state, requireLocation(attacker));
  const targetSlot = slotForLocation(state, requireLocation(target));
  return rules.attackRangeSlots.some(
    (range) =>
      range.includes(attackerSlot) && range.includes(targetSlot),
  );
}

function slotForLocation(state: GameState, locationId: LocationId): string {
  const slot = state.locations.find((location) => location.id === locationId)?.slotId;
  if (slot === undefined) {
    throw new EngineError("INVALID_SETUP", `Unknown location ${locationId}`);
  }
  return slot;
}

function replacePlayer(
  players: readonly PlayerState[],
  id: PlayerId,
  replacement: PlayerState,
): readonly PlayerState[] {
  return players.map((player) => (player.id === id ? replacement : player));
}

function copyPlayer(player: PlayerState): PlayerState {
  return {
    ...player,
    character: { ...player.character },
    equipmentIds: [...player.equipmentIds],
  };
}

function assertRules(
  rules: EngineRules,
  locations: GameState["locations"],
): void {
  const slotIds = locations.map((location) => location.slotId);
  const knownSlots = new Set(slotIds);
  if (knownSlots.size !== slotIds.length) {
    throw new EngineError("INVALID_RULES", "Board slot ids must be unique");
  }
  for (const sides of [...rules.movementDice, ...rules.attackDice]) {
    if (!Number.isSafeInteger(sides) || sides < 2) {
      throw new EngineError(
        "INVALID_RULES",
        "Dice must have at least two sides",
      );
    }
  }
  const minimum = 2;
  const maximum = rules.movementDice[0] + rules.movementDice[1];
  if (
    !Number.isInteger(rules.unrestrictedMovementTotal) ||
    rules.unrestrictedMovementTotal < minimum ||
    rules.unrestrictedMovementTotal > maximum
  ) {
    throw new EngineError(
      "INVALID_RULES",
      "Unrestricted movement total is outside the dice range",
    );
  }
  for (let total = minimum; total <= maximum; total += 1) {
    if (total === rules.unrestrictedMovementTotal) continue;
    const destinationSlot = rules.movementSlotByTotal[total];
    if (destinationSlot === undefined || !knownSlots.has(destinationSlot)) {
      throw new EngineError(
        "INVALID_RULES",
        `Movement total ${total} needs a known board slot`,
      );
    }
  }
  const rangedSlots = new Set(rules.attackRangeSlots.flat());
  if (slotIds.some((id) => !rangedSlots.has(id))) {
    throw new EngineError(
      "INVALID_RULES",
      "Every board slot must belong to an attack range",
    );
  }
}

function assertUnique(values: readonly string[], description: string): void {
  if (new Set(values).size !== values.length) {
    invalidSetup(`Duplicate ${description}`);
  }
}

function invalidSetup(message: string): never {
  throw new EngineError("INVALID_SETUP", message);
}
