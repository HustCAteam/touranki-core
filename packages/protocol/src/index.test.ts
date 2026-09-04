import assert from "node:assert/strict";
import test from "node:test";

import { isSystemStatusDto, PROTOCOL_VERSION } from "./index.ts";

test("system handshake guard accepts the public authority descriptor", () => {
  assert.equal(
    isSystemStatusDto({
      protocolVersion: PROTOCOL_VERSION,
      service: "touranki-authority",
      status: "ok",
      dataMode: "canonical_layers",
      authority: {
        domainVersion: 1,
        stateModel: "server_authoritative",
        hiddenInformation: "server_only",
        randomness: "server_owned_seeded_stream",
      },
    }),
    true,
  );
});

test("system handshake guard rejects a client-authoritative state", () => {
  assert.equal(
    isSystemStatusDto({
      protocolVersion: PROTOCOL_VERSION,
      service: "touranki-authority",
      status: "ok",
      dataMode: "canonical_layers",
      authority: {
        domainVersion: 1,
        stateModel: "client_authoritative",
        hiddenInformation: "server_only",
        randomness: "server_owned_seeded_stream",
      },
    }),
    false,
  );
});
