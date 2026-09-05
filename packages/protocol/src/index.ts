export * from "./demo.ts";
export const PROTOCOL_VERSION = 1 as const;
export const SYSTEM_ENDPOINT = "/api/system" as const;

export interface AuthorityDescriptorDto {
  readonly domainVersion: number;
  readonly stateModel: "server_authoritative";
  readonly hiddenInformation: "server_only";
  readonly randomness: "server_owned_seeded_stream";
}

export interface SystemStatusDto {
  readonly protocolVersion: typeof PROTOCOL_VERSION;
  readonly service: "touranki-authority";
  readonly status: "ok";
  readonly dataMode: "canonical_layers";
  readonly authority: AuthorityDescriptorDto;
}

export function isSystemStatusDto(value: unknown): value is SystemStatusDto {
  if (typeof value !== "object" || value === null) return false;
  const candidate = value as Partial<SystemStatusDto>;
  const authority = candidate.authority as Partial<AuthorityDescriptorDto> | undefined;
  return (
    candidate.protocolVersion === PROTOCOL_VERSION &&
    candidate.service === "touranki-authority" &&
    candidate.status === "ok" &&
    candidate.dataMode === "canonical_layers" &&
    authority?.stateModel === "server_authoritative" &&
    authority.hiddenInformation === "server_only" &&
    authority.randomness === "server_owned_seeded_stream" &&
    typeof authority.domainVersion === "number"
  );
}
