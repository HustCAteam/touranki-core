import type { GameState, Phase, PlayerState } from "./model.ts";

const PHASES: readonly Phase[] = [
  "movement",
  "location_action",
  "attack",
  "victory_check",
  "turn_end",
];

export function serializeGameState(state: GameState): string {
  return JSON.stringify(state);
}

export function deserializeGameState(serialized: string): GameState {
  const value: unknown = JSON.parse(serialized);
  if (!isGameState(value)) {
    throw new TypeError("Serialized value is not a valid GameState v1");
  }
  return value;
}

export function isGameState(value: unknown): value is GameState {
  if (!isRecord(value)) return false;
  if (
    value.schemaVersion !== 1 ||
    typeof value.gameId !== "string" ||
    !isNonNegativeInteger(value.revision) ||
    !isRecord(value.rng) ||
    value.rng.algorithm !== "mulberry32-v1" ||
    !isUint32(value.rng.state) ||
    !isRecord(value.turn) ||
    !isPositiveInteger(value.turn.number) ||
    typeof value.turn.activePlayerId !== "string" ||
    !isPhase(value.turn.phase) ||
    !Array.isArray(value.players) ||
    !value.players.every(isPlayerState) ||
    !Array.isArray(value.locations) ||
    !value.locations.every(isLocation) ||
    !Array.isArray(value.decks) ||
    !value.decks.every(isDeck)
  ) {
    return false;
  }
  if (
    value.pendingMovement !== null &&
    (!isRecord(value.pendingMovement) ||
      !isDiePairRoll(value.pendingMovement.roll) ||
      !isStringArray(value.pendingMovement.allowedLocationIds))
  ) {
    return false;
  }

  const state = value as unknown as GameState;
  const playerIds = state.players.map((player) => player.id);
  const locationIds = state.locations.map((location) => location.id);
  const slotIds = state.locations.map((location) => location.slotId);
  const knownLocations = new Set(locationIds);
  const active = state.players.find(
    (player) => player.id === state.turn.activePlayerId,
  );
  return (
    new Set(playerIds).size === playerIds.length &&
    new Set(locationIds).size === locationIds.length &&
    new Set(slotIds).size === slotIds.length &&
    active?.alive === true &&
    state.players.every(
      (player) =>
        player.alive === (player.damage < player.character.hp) &&
        (player.alive
          ? player.locationId !== null && knownLocations.has(player.locationId)
          : player.locationId === null),
    ) &&
    (state.pendingMovement === null ||
      (state.turn.phase === "movement" &&
        state.pendingMovement.allowedLocationIds.every((id) =>
          knownLocations.has(id),
        )))
  );
}

function isPlayerState(value: unknown): value is PlayerState {
  return (
    isRecord(value) &&
    typeof value.id === "string" &&
    isRecord(value.character) &&
    typeof value.character.id === "string" &&
    isPositiveInteger(value.character.hp) &&
    isNonNegativeInteger(value.damage) &&
    typeof value.alive === "boolean" &&
    typeof value.revealed === "boolean" &&
    (value.locationId === null || typeof value.locationId === "string") &&
    isStringArray(value.equipmentIds)
  );
}

function isLocation(value: unknown): boolean {
  return (
    isRecord(value) &&
    typeof value.id === "string" &&
    typeof value.slotId === "string"
  );
}

function isDeck(value: unknown): boolean {
  return (
    isRecord(value) &&
    typeof value.id === "string" &&
    isStringArray(value.drawPile) &&
    isStringArray(value.discardPile)
  );
}

function isDiePairRoll(value: unknown): boolean {
  return (
    isRecord(value) &&
    isPositiveInteger(value.first) &&
    isPositiveInteger(value.second) &&
    value.total === value.first + value.second
  );
}

function isPhase(value: unknown): value is Phase {
  return typeof value === "string" && PHASES.includes(value as Phase);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isStringArray(value: unknown): value is string[] {
  return Array.isArray(value) && value.every((item) => typeof item === "string");
}

function isPositiveInteger(value: unknown): value is number {
  return typeof value === "number" && Number.isInteger(value) && value > 0;
}

function isNonNegativeInteger(value: unknown): value is number {
  return typeof value === "number" && Number.isInteger(value) && value >= 0;
}

function isUint32(value: unknown): value is number {
  return isNonNegativeInteger(value) && value < 0x1_0000_0000;
}
