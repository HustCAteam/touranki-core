import type { DemoAction, DemoCard, DemoCommand, DemoTeam, DemoView } from "@hustcateam/protocol";
import { createGame, reduceGame } from "./engine.ts";
import { nextUint32 } from "./rng.ts";
import type { EngineRules, GameState, GameCommand } from "./model.ts";

// All names, effects, HP, factions and victory rules below are demo inventions.
export const DEMO_LOCATIONS = [
  { id: "shrine", name: "雾间神社", description: "回复 1 点体力", sector: 0, totals: "2 · 3" },
  { id: "forest", name: "萤火之森", description: "抽取一张术牌", sector: 0, totals: "4" },
  { id: "lake", name: "月镜之湖", description: "抽取一张术牌", sector: 1, totals: "5" },
  { id: "village", name: "旧日里巷", description: "回复 1 点体力", sector: 1, totals: "6" },
  { id: "library", name: "星见书阁", description: "抽取一张术牌", sector: 2, totals: "8" },
  { id: "mountain", name: "风息山顶", description: "抽取一张术牌", sector: 2, totals: "9 · 10" },
] as const;
const NAMES = ["旅人 · 你", "雾羽", "星见", "月白"];
export const DEMO_CARD_NAMES: Record<DemoCard, string> = { heal: "春息", strike: "灵击", insight: "窥月" };
export const DEMO_RULES: EngineRules = {
  movementDice: [6, 4], attackDice: [6, 4], unrestrictedMovementTotal: 7,
  movementSlotByTotal: { 2: "s0", 3: "s0", 4: "s1", 5: "s2", 6: "s3", 8: "s4", 9: "s5", 10: "s5" },
  attackRangeSlots: [["s0", "s1"], ["s2", "s3"], ["s4", "s5"]],
};
interface DemoSecret { team: DemoTeam; hand: DemoCard[]; intel: Record<string, DemoTeam> }
interface DemoLog { id: number; text: string; readers: string[] | null }
export interface DemoState {
  game: GameState;
  secrets: Record<string, DemoSecret>;
  cardUsed: boolean;
  outcome: DemoView["outcome"];
  log: DemoLog[];
  lastRoll: DemoView["lastRoll"];
}

export function createDemo(gameId: string, seed: number): DemoState {
  let game = createGame({ gameId, seed, activePlayerId: "p0",
    locations: DEMO_LOCATIONS.map((l, i) => ({ id: l.id, slotId: `s${i}` })),
    players: NAMES.map((_, i) => ({ id: `p${i}`, character: { id: `demo.avatar.${i}`, hp: 10 },
      damage: 0, alive: true, revealed: false, locationId: DEMO_LOCATIONS[i]!.id, equipmentIds: [] })),
  });
  const teams: DemoTeam[] = ["dawn", "dawn", "dusk", "dusk"];
  for (let i = teams.length - 1; i > 0; i--) {
    const roll = nextUint32(game.rng); game = { ...game, rng: roll.rng };
    const j = roll.value % (i + 1); [teams[i], teams[j]] = [teams[j]!, teams[i]!];
  }
  return { game, secrets: Object.fromEntries(NAMES.map((_, i) => [`p${i}`, {
    team: teams[i]!, hand: ["heal", "strike", "insight"], intel: {},
  }])), cardUsed: false, outcome: null, lastRoll: null,
    log: [{ id: 1, text: "结界落下。四位旅人，各藏一份身份。", readers: null }] };
}
const name = (id: string) => NAMES[Number(id.slice(1))] ?? "旅人";
const teamName = (team: DemoTeam) => team === "dawn" ? "守曦" : "逐夜";
function append(state: DemoState, text: string, readers: string[] | null = null): void {
  state.log.push({ id: (state.log.at(-1)?.id ?? 0) + 1, text, readers });
  state.log = state.log.slice(-160);
}
function engine(state: DemoState, command: GameCommand): void {
  const result = reduceGame(state.game, command, DEMO_RULES);
  state.game = result.state;
  for (const event of result.events) {
    if (event.type === "movement_rolled" || event.type === "attack_rolled") {
      state.lastRoll = { first: event.roll.first, second: event.roll.second, kind: event.type === "movement_rolled" ? "movement" : "attack" };
    }
    if (event.type === "player_moved") append(state, `${name(event.playerId)} 前往${DEMO_LOCATIONS.find(l => l.id === event.to)!.name}。`);
    if (event.type === "movement_choice_required") append(state, `${name(event.playerId)} 掷出 7，可自由选择目的地。`);
    if (event.type === "attack_rolled") append(state, `${name(event.attackerId)} 攻击${name(event.targetPlayerId)}：${event.roll.first} / ${event.roll.second}，造成 ${event.damage} 点伤害。`);
    if (event.type === "player_died") append(state, `${name(event.playerId)} 退场，身份揭晓：${teamName(state.secrets[event.playerId]!.team)}。`);
  }
}
function sameSector(game: GameState, a: string, b: string): boolean {
  const loc = (id: string) => DEMO_LOCATIONS.find(l => l.id === game.players.find(p => p.id === id)?.locationId);
  return loc(a)?.sector === loc(b)?.sector;
}

export function legalDemoActions(state: DemoState, viewer: string): DemoAction[] {
  if (state.outcome || state.game.turn.activePlayerId !== viewer || !state.game.players.find(p => p.id === viewer)?.alive) return [];
  const phase = state.game.turn.phase;
  if (phase === "movement") return state.game.pendingMovement
    ? state.game.pendingMovement.allowedLocationIds.map(locationId => ({ label: `前往${DEMO_LOCATIONS.find(l => l.id === locationId)!.name}`, command: { type: "move", locationId } }))
    : [{ label: "掷骰移动", command: { type: "roll" } }];
  if (phase === "location_action") return [{ label: "获取地点补给", command: { type: "supply" } }];
  if (phase !== "attack") return [];
  const others = state.game.players.filter(p => p.id !== viewer && p.alive);
  const actions: DemoAction[] = others.filter(p => sameSector(state.game, viewer, p.id))
    .map(p => ({ label: `攻击${name(p.id)}`, command: { type: "attack", targetId: p.id } }));
  if (!state.cardUsed) for (const card of new Set(state.secrets[viewer]!.hand)) {
    const targets = card === "heal" ? state.game.players.filter(p => p.id === viewer && p.damage > 0) : others;
    for (const p of targets) actions.push({ label: `${DEMO_CARD_NAMES[card]} → ${name(p.id)}`, command: { type: "card", card, targetId: p.id } });
  }
  actions.push({ label: "结束回合", command: { type: "end" } });
  return actions;
}
function hurt(state: DemoState, id: string, delta: number): void {
  state.game = { ...state.game, players: state.game.players.map(p => {
    if (p.id !== id) return p;
    const damage = Math.max(0, Math.min(p.character.hp, p.damage + delta));
    const alive = damage < p.character.hp;
    if (!alive) append(state, `${name(id)} 退场，身份揭晓：${teamName(state.secrets[id]!.team)}。`);
    return { ...p, damage, alive, revealed: p.revealed || !alive, locationId: alive ? p.locationId : null };
  }) };
}
function victory(state: DemoState, timedOut = false): void {
  const living = new Set(state.game.players.filter(p => p.alive).map(p => state.secrets[p.id]!.team));
  if (living.size === 1) state.outcome = { winner: [...living][0]!, reason: "对方阵营已全部退场" };
  else if (timedOut) {
    const score = { dawn: 0, dusk: 0 };
    for (const p of state.game.players) score[state.secrets[p.id]!.team] += Math.max(0, p.character.hp - p.damage);
    state.outcome = { winner: score.dawn === score.dusk ? "draw" : score.dawn > score.dusk ? "dawn" : "dusk", reason: `48 回合结界结束，剩余体力：守曦 ${score.dawn} / 逐夜 ${score.dusk}` };
  }
  if (state.outcome) append(state, state.outcome.winner === "draw" ? "结界散去，双方平局。" : `${teamName(state.outcome.winner)}阵营获胜。`);
}
function finishTurn(state: DemoState): void {
  victory(state, state.game.turn.number >= 48);
  if (state.outcome) return;
  engine(state, { type: "complete_victory_check" });
  engine(state, { type: "end_turn" }); state.cardUsed = false;
}

export function applyDemoCommand(original: DemoState, actor: string, command: DemoCommand): DemoState {
  const allowed = legalDemoActions(original, actor).some(a =>
    a.command.type === command.type && JSON.stringify(Object.entries(a.command).sort()) === JSON.stringify(Object.entries(command).sort()));
  if (!allowed) throw new Error("当前不能进行此操作");
  const state: DemoState = structuredClone(original);
  switch (command.type) {
    case "roll": engine(state, { type: "roll_movement" }); break;
    case "move": engine(state, { type: "choose_movement_destination", locationId: command.locationId }); break;
    case "supply": {
      const location = state.game.players.find(p => p.id === actor)!.locationId;
      if (location === "shrine" || location === "village") {
        hurt(state, actor, -1); append(state, `${name(actor)} 在此休息，回复 1 点体力。`);
      } else if (state.secrets[actor]!.hand.length < 4) {
        const roll = nextUint32(state.game.rng); state.game = { ...state.game, rng: roll.rng };
        state.secrets[actor]!.hand.push((["heal", "strike", "insight"] as const)[roll.value % 3]!);
        append(state, `${name(actor)} 获得一张术牌。`);
      } else append(state, `${name(actor)} 的手牌已满（4 张）。`);
      engine(state, { type: "skip_location_action" }); break;
    }
    case "attack": engine(state, { type: "roll_attack", targetPlayerId: command.targetId }); finishTurn(state); break;
    case "end": engine(state, { type: "skip_attack" }); finishTurn(state); break;
    case "card": {
      const secret = state.secrets[actor]!;
      secret.hand.splice(secret.hand.indexOf(command.card), 1); state.cardUsed = true;
      append(state, `${name(actor)} 对${name(command.targetId)}使用${DEMO_CARD_NAMES[command.card]}。`);
      if (command.card === "heal") hurt(state, actor, -3);
      if (command.card === "strike") hurt(state, command.targetId, 2);
      if (command.card === "insight") {
        secret.intel[command.targetId] = state.secrets[command.targetId]!.team;
        append(state, `窥月：${name(command.targetId)}属于${teamName(secret.intel[command.targetId]!)}阵营。`, [actor]);
      }
      victory(state); break;
    }
  }
  // One client action = one revision, even when several engine phases resolve.
  state.game = { ...state.game, revision: original.game.revision + 1 };
  return state;
}

export function projectDemo(state: DemoState, viewer: string | null): DemoView {
  const own = viewer ? state.secrets[viewer] : undefined;
  return {
    demoVersion: 1, gameId: state.game.gameId, revision: state.game.revision,
    turn: state.game.turn.number, activePlayerId: state.game.turn.activePlayerId,
    phase: state.game.turn.phase === "movement" || state.game.turn.phase === "location_action" ? state.game.turn.phase : "attack", outcome: state.outcome ? { ...state.outcome } : null,
    players: state.game.players.map(p => ({ id: p.id, name: name(p.id), hp: Math.max(0, 10 - p.damage), maxHp: 10,
      alive: p.alive, locationId: p.locationId, isYou: p.id === viewer,
      team: p.id === viewer || p.revealed || state.outcome ? state.secrets[p.id]!.team : own?.intel[p.id] ?? null,
      handCount: state.secrets[p.id]!.hand.length })),
    locations: DEMO_LOCATIONS.map(l => ({ ...l })), hand: [...(own?.hand ?? [])],
    actions: viewer ? legalDemoActions(state, viewer) : [],
    log: state.log.filter(l => l.readers === null || (viewer !== null && l.readers.includes(viewer)))
      .map(l => ({ id: l.id, text: l.text, private: l.readers !== null })),
    lastRoll: state.lastRoll ? { ...state.lastRoll } : null,
  };
}

/** Bots reason from exactly the same observer view as humans; no secret-state targeting. */
export function chooseDemoBotCommand(view: DemoView): DemoCommand {
  const self = view.players.find(p => p.id === view.activePlayerId)!;
  const targets = view.players.filter(p => p.alive && p.id !== self.id && (p.team === null || p.team !== self.team));
  const targetRank = (id: string) => {
    const p = targets.find(p => p.id === id);
    return p ? (p.team !== null ? 30 : 10) + (10 - p.hp) : -100;
  };
  const rank = ({ command: c }: DemoAction): number => {
    if (c.type === "card") {
      if (c.card === "heal") return self.hp <= 7 ? 100 : -20;
      if (c.card === "insight") return targets.find(p => p.id === c.targetId)?.team === null ? 70 : -20;
      return targetRank(c.targetId) + 30;
    }
    if (c.type === "attack") return targetRank(c.targetId);
    if (c.type === "end") return 0;
    return 1;
  };
  const action = [...view.actions].sort((a, b) => rank(b) - rank(a))[0];
  if (!action) throw new Error("Bot has no legal action");
  return action.command;
}

export function advanceDemoBots(original: DemoState): DemoState {
  let state = original;
  for (let step = 0; !state.outcome && (state.game.turn.activePlayerId !== "p0" || !state.game.players[0]!.alive); step++) {
    if (step > 500) throw new Error("Bot turn limit exceeded");
    const actor = state.game.turn.activePlayerId;
    state = applyDemoCommand(state, actor, chooseDemoBotCommand(projectDemo(state, actor)));
  }
  return state;
}
