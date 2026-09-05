export * from "./demo.ts";
export * from "./model.ts";
export * from "./rng.ts";
export * from "./engine.ts";
export * from "./serialization.ts";

export const DOMAIN_VERSION = 1 as const;

export interface AuthorityDescriptor {
  readonly domainVersion: typeof DOMAIN_VERSION;
  readonly stateModel: "server_authoritative";
  readonly hiddenInformation: "server_only";
  readonly randomness: "server_owned_seeded_stream";
}

export function describeAuthority(): Readonly<AuthorityDescriptor> {
  return Object.freeze({
    domainVersion: DOMAIN_VERSION,
    stateModel: "server_authoritative",
    hiddenInformation: "server_only",
    randomness: "server_owned_seeded_stream",
  });
}
