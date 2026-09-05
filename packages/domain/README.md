# Domain engine

`@hustcateam/domain` is the deterministic, serializable rules boundary. It has no
filesystem, network, DOM, Electron, protocol, or canonical-data dependency.

The server or a future data adapter must assemble `EngineRules` explicitly and
pass them to `reduceGame`. In particular, `movementSlotByTotal` is intentionally
required: the current reconstruction data confirms dice and board-slot behavior
but does not establish the original point-to-slot mapping. Missing mappings fail
validation instead of receiving a playable default.

The current `ENG-001` slice includes:

- serializable game, player, character, location, deck, card, equipment, effect,
  turn, and RNG types;
- Mulberry32 v1 seeded dice with an explicit state snapshot;
- movement, optional location/attack transitions, accumulated attack damage,
  death removal/reveal, victory-check boundary, and dead-player turn skipping;
- a pure `reduceGame(state, command, rules)` API that returns state plus events;
- structural `GameState` v1 JSON validation.

It deliberately does not implement historical point-to-slot values, location
effects, equipment disposition on death, identity projections, player-count
setup, or victory conditions. Those remain later task boundaries.
