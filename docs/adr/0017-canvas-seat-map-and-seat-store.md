# 0017. Seat map: one canvas, a typed-array seat store outside React, batched drawing

- **Status:** Accepted
- **Date:** 2026-12-16
- **Step:** 10

## Context

The seat map must show up to 20,000 seats, change colour as seats are held and sold (live from step 26, up to every 100 ms per event), pan and zoom smoothly on a laptop and on a 360 px phone, and show status by more than colour (spec 17.2). Seat selection (step 16) will build on the same map. The API already sends the data in columns (`seat_x[]`, `seat_y[]`, `seat_tier[]`, a status string and a versions array), addressed by `seat_idx`.

## Options

**Drawing**

1. **One DOM or SVG element per seat.** Easy hit testing, CSS styling and accessibility per seat; but 20,000 elements make layout, style recalculation and every pan or zoom slow, and React reconciling 20,000 children on each status change is worse.
2. **One 2D canvas.** Drawing cost depends on how drawing is batched, not on the element count; pan and zoom are a redraw. Needs its own hit testing, tooltips and a text alternative.
3. **WebGL.** Fastest for very large counts, but much more code (shaders, text, patterns) for a size a 2D canvas handles.

**Seat state**

1. **React state or Zustand** (an array of seat objects). Every diff creates new arrays or objects and re-renders subscribers; 20,000 objects cost memory and garbage collection.
2. **A plain class with typed arrays** (`Int32Array` positions, `Uint8Array` tier and status, `Float64Array` versions), mutated in place, with a subscribe method. React components that need numbers (legend, summary) subscribe with `useSyncExternalStore`; the canvas subscribes directly.

## Decision

- **Canvas 2D** (option 2) with a `SeatStore` class (option 2), as spec 17.2 already sketched.
- **Batch by look:** each frame groups visible seats into "available, tier t", "held, tier t" and "sold" with a counting sort into preallocated typed arrays, then draws each group as one path with one fill: about 2 × tiers + 1 fills per frame whatever the seat count. No objects are created per seat per frame. Seats off screen are skipped. Below 1.5 px radius seats are squares (`rect`), which is much cheaper than `arc`.
- **Status not by colour alone:** held seats are the tier colour faded to 45 % with a diagonal stripe pattern; sold seats are grey with a cross (the cross from 3 px radius up, where it is visible).
- **At most one redraw per animation frame:** store changes and input only schedule a frame (`FrameScheduler`).
- **Per-seat versions** (ADR-0008) in the store: `applyChanges` applies a change only if its version is newer; `applySnapshot` takes a seat's snapshot value unless the store already holds a newer version (so a cached or slow snapshot cannot undo a newer diff).
- **Hit testing with a uniform grid** built once (seats never move): cells sized for about one seat, stored as two `Int32Array`s (cell start, seat indexes). A hover is a handful of distance checks.
- **Seat size from the data:** the median nearest-neighbour distance of a sample of seats, so layouts in any unit look the same.
- **React owns only the element, buttons and tooltip.** `SeatMapController` (a plain class) owns the view, input and drawing, so it is tested without a browser; the renderer takes a minimal context interface, so its batching is tested with a fake context.
- **Text alternative:** the canvas is `role="img"` labelled with the seat summary; the legend lists counts per status and per tier.

## Consequences

- Measured in headless Edge (1280 × 900): drawing all 20,000 seats takes 3.1 ms per frame (median; 6.1 ms p95) at device pixel ratio 1 and 3.5 ms at 2; zoomed in 1.3 to 1.5 ms. A hit test costs about 1 µs.
- Individual seats are not keyboard-focusable; screen-reader users get the summary and per-tier counts, not seat-by-seat navigation. Seat selection (step 16) must add an accessible alternative (for example "best available N seats" or a list per section).
- At far zoom-out the hatch and cross are too small to see; held and sold seats are then distinguished by fade and grey only, and the legend counts carry the information.
- jsdom has no canvas: page tests cover data loading, legend and summary; drawing is covered by unit tests with a fake context and was checked by hand in a real browser.
- Revisit WebGL only if venues grow well beyond 20,000 seats or frames exceed ~8 ms on target phones.

## References

Spec 13.2–13.3, 17.2; ADR-0008; `frontend/src/seatmap/` (`SeatStore.ts`, `renderer.ts`, `SeatMapController.ts`, `SeatMapCanvas.tsx`); [modules/frontend.md](../modules/frontend.md#seat-map).
