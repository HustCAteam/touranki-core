export type GameId = string;
export type PlayerId = string;
export type CharacterId = string;
export type LocationId = string;
export type DeckId = string;
export type CardId = string;
export type EquipmentId = string;
export type EffectId = string;

export type Phase =
  | "movement"
  | "location_action"
  | "attack"
  | "victory_check"
  | "turn_end";

export interface Character {
  readonly id: CharacterId;
  readonly hp: number;
}

export interface Location {
  readonly id: LocationId;
  readonly slotId: string;
}

export interface Card {
  readonly id: CardId;
  readonly deckId: DeckId;
  readonly effectIds: readonly EffectId[];
}

export interface Deck {
  readonly id: DeckId;
  readonly drawPile: readonly CardId[];
  readonly discardPile: readonly CardId[];
}

export interface Equipment {
  readonly id: EquipmentId;
  readonly effectIds: readonly EffectId[];
}

export interface Effect {
  readonly id: EffectId;
  readonly trigger: string;
}

export interface PlayerState {
  readonly id: PlayerId;
  readonly character: Character;
  readonly damage: number;
  readonly alive: boolean;
  readonly revealed: boolean;
  readonly locationId: LocationId | null;
  readonly equipmentIds: readonly EquipmentId[];
}

export interface DiePairRoll {
  readonly first: number;
  readonly second: number;
  readonly total: number;
}

export interface PendingMovementChoice {
  readonly roll: Readonly<DiePairRoll>;
  readonly allowedLocationIds: readonly LocationId[];
}

export interface TurnState {
  readonly number: number;
  readonly activePlayerId: PlayerId;
  readonly phase: Phase;
}

export interface RngState {
  readonly algorithm: "mulberry32-v1";
  readonly state: number;
}

export interface GameState {
  readonly schemaVersion: 1;
  readonly gameId: GameId;
  readonly revision: number;
  readonly rng: RngState;
  readonly turn: TurnState;
  readonly players: readonly PlayerState[];
  readonly locations: readonly Location[];
  readonly decks: readonly Deck[];
  readonly pendingMovement: PendingMovementChoice | null;
}

export interface EngineRules {
  readonly movementDice: readonly [number, number];
  readonly attackDice: readonly [number, number];
  readonly unrestrictedMovementTotal: number;
  readonly movementSlotByTotal: Readonly<Record<number, string>>;
  readonly attackRangeSlots: readonly (readonly string[])[];
}

export type GameCommand =
  | { readonly type: "roll_movement" }
  | {
      readonly type: "choose_movement_destination";
      readonly locationId: LocationId;
    }
  | { readonly type: "skip_location_action" }
  | { readonly type: "roll_attack"; readonly targetPlayerId: PlayerId }
  | { readonly type: "skip_attack" }
  | { readonly type: "complete_victory_check" }
  | { readonly type: "end_turn" };

export type DomainEvent =
  | {
      readonly type: "movement_rolled";
      readonly playerId: PlayerId;
      readonly roll: Readonly<DiePairRoll>;
    }
  | {
      readonly type: "movement_choice_required";
      readonly playerId: PlayerId;
      readonly allowedLocationIds: readonly LocationId[];
    }
  | {
      readonly type: "player_moved";
      readonly playerId: PlayerId;
      readonly from: LocationId;
      readonly to: LocationId;
    }
  | {
      readonly type: "phase_changed";
      readonly from: Phase;
      readonly to: Phase;
    }
  | {
      readonly type: "attack_rolled";
      readonly attackerId: PlayerId;
      readonly targetPlayerId: PlayerId;
      readonly roll: Readonly<DiePairRoll>;
      readonly damage: number;
    }
  | {
      readonly type: "damage_applied";
      readonly playerId: PlayerId;
      readonly amount: number;
      readonly totalDamage: number;
    }
  | { readonly type: "player_died"; readonly playerId: PlayerId }
  | {
      readonly type: "turn_started";
      readonly number: number;
      readonly playerId: PlayerId;
    };

export interface Transition {
  readonly state: GameState;
  readonly events: readonly DomainEvent[];
}
