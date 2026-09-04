import assert from "node:assert/strict";
import test from "node:test";

import { describeAuthority } from "./index.ts";

test("authority descriptor makes the trust boundary explicit", () => {
  assert.deepEqual(describeAuthority(), {
    domainVersion: 1,
    stateModel: "server_authoritative",
    hiddenInformation: "server_only",
    randomness: "server_owned_seeded_stream",
  });
});
