import assert from "node:assert/strict";
import test from "node:test";
import { isDemoCommand } from "./demo.ts";
test("wire commands reject forged identity, malformed IDs and unknown card effects", () => {
  for (const input of [null, [], {}, { type: "roll", actor: "p1" }, { type: "card", card: "kill", targetId: "p1" }, { type: "attack", targetId: 4 }]) assert.equal(isDemoCommand(input), false);
  for (const input of [{ type: "roll" }, { type: "move", locationId: "lake" }, { type: "card", card: "insight", targetId: "p1" }]) assert.equal(isDemoCommand(input), true);
});
