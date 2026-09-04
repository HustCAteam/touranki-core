import type { DiePairRoll, RngState } from "./model.ts";

const UINT32_RANGE = 0x1_0000_0000;

export interface RandomResult<T> {
  readonly value: T;
  readonly rng: RngState;
}

export function createRng(seed: number): RngState {
  if (!Number.isSafeInteger(seed)) {
    throw new TypeError("RNG seed must be a safe integer");
  }
  return { algorithm: "mulberry32-v1", state: seed >>> 0 };
}

export function nextUint32(rng: RngState): RandomResult<number> {
  assertRng(rng);
  const state = (rng.state + 0x6d2b79f5) >>> 0;
  let value = state;
  value = Math.imul(value ^ (value >>> 15), value | 1);
  value ^= value + Math.imul(value ^ (value >>> 7), value | 61);
  value = (value ^ (value >>> 14)) >>> 0;
  return { value, rng: { algorithm: "mulberry32-v1", state } };
}

export function rollDie(rng: RngState, sides: number): RandomResult<number> {
  if (!Number.isSafeInteger(sides) || sides < 2 || sides > UINT32_RANGE) {
    throw new RangeError("Die sides must be an integer between 2 and 2^32");
  }

  const acceptanceLimit = Math.floor(UINT32_RANGE / sides) * sides;
  let cursor = rng;
  while (true) {
    const sample = nextUint32(cursor);
    cursor = sample.rng;
    if (sample.value < acceptanceLimit) {
      return { value: (sample.value % sides) + 1, rng: cursor };
    }
  }
}

export function rollDiePair(
  rng: RngState,
  sides: readonly [number, number],
): RandomResult<Readonly<DiePairRoll>> {
  const first = rollDie(rng, sides[0]);
  const second = rollDie(first.rng, sides[1]);
  return {
    value: {
      first: first.value,
      second: second.value,
      total: first.value + second.value,
    },
    rng: second.rng,
  };
}

function assertRng(rng: RngState): void {
  if (
    rng.algorithm !== "mulberry32-v1" ||
    !Number.isInteger(rng.state) ||
    rng.state < 0 ||
    rng.state >= UINT32_RANGE
  ) {
    throw new TypeError("Invalid mulberry32-v1 state");
  }
}
