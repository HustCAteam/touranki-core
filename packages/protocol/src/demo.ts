/** Project-created playable demo contract; no claim of historical accuracy. */
export const DEMO_VERSION = 1 as const;
export type DemoTeam = "dawn" | "dusk";
export type DemoCard = "heal" | "strike" | "insight";
export type DemoCommand =
  | { type: "roll" }
  | { type: "move"; locationId: string }
  | { type: "supply" }
  | { type: "attack"; targetId: string }
  | { type: "card"; card: DemoCard; targetId: string }
  | { type: "end" };
export interface DemoAction { label: string; command: DemoCommand }
export interface DemoPlayerView {
  id: string;
  name: string;
  hp: number;
  maxHp: number;
  alive: boolean;
  locationId: string | null;
  team: DemoTeam | null;
  handCount: number;
  isYou: boolean;
}
export interface DemoView {
  demoVersion: typeof DEMO_VERSION;
  gameId: string;
  revision: number;
  turn: number;
  activePlayerId: string;
  phase: "movement" | "location_action" | "attack";
  outcome: { winner: DemoTeam | "draw"; reason: string } | null;
  players: DemoPlayerView[];
  locations: { id: string; name: string; description: string; sector: number; totals: string }[];
  hand: DemoCard[];
  actions: DemoAction[];
  log: { id: number; text: string; private: boolean }[];
  lastRoll: { first: number; second: number; kind: "movement" | "attack" } | null;
}

export function isDemoCommand(input: unknown): input is DemoCommand {
  if (!input || typeof input !== "object" || Array.isArray(input)) return false;
  const value = input as Record<string, unknown>;
  const keys = Object.keys(value).sort().join(",");
  const id = (v: unknown) => typeof v === "string" && v.length > 0 && v.length <= 80;
  switch (value.type) {
    case "roll": case "supply": case "end": return keys === "type";
    case "move": return keys === "locationId,type" && id(value.locationId);
    case "attack": return keys === "targetId,type" && id(value.targetId);
    case "card": return keys === "card,targetId,type" && id(value.targetId) && ["heal", "strike", "insight"].includes(String(value.card));
    default: return false;
  }
}
