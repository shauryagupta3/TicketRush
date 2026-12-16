import {
  type DrawStats,
  type DrawStyle,
  drawSeatMap,
  SEAT_RADIUS_RATIO,
  type SeatCanvasContext,
  SeatBuckets,
} from './renderer'
import type { SeatStore } from './SeatStore'
import {
  fitView,
  MAX_ZOOM,
  MIN_ZOOM,
  panBy,
  type Size,
  screenToWorld,
  type View,
  wheelZoomFactor,
  worldToScreen,
  zoomAt,
} from './viewport'

/**
 * Runs `callback` at most once per animation frame, however often
 * `schedule()` is called in between. Many seat changes in one frame cost one
 * redraw.
 */
export class FrameScheduler {
  private pending: number | null = null
  private readonly callback: () => void
  private readonly request: (cb: () => void) => number
  private readonly cancelRequest: (id: number) => void

  constructor(
    callback: () => void,
    request: (cb: () => void) => number = (cb) => requestAnimationFrame(cb),
    cancelRequest: (id: number) => void = (id) => cancelAnimationFrame(id),
  ) {
    this.callback = callback
    this.request = request
    this.cancelRequest = cancelRequest
  }

  schedule() {
    if (this.pending !== null) return
    this.pending = this.request(() => {
      this.pending = null
      this.callback()
    })
  }

  cancel() {
    if (this.pending !== null) this.cancelRequest(this.pending)
    this.pending = null
  }
}

/** The seat under the pointer and where it is on screen (CSS pixels). */
export interface HoveredSeat {
  index: number
  x: number
  y: number
}

export interface SeatMapControllerOptions {
  store: SeatStore
  style: DrawStyle
  /** Called when the pointed-at seat changes; null when there is none. */
  onHover?: (seat: HoveredSeat | null) => void
  /** For tests; defaults to requestAnimationFrame. */
  scheduler?: (draw: () => void) => FrameScheduler
}

/** A pointer that moves less than this between down and up is a tap. */
const TAP_SLOP_PX = 6
/** Hover hit area, so small seats are still easy to point at. */
const MIN_HIT_RADIUS_PX = 8
const BUTTON_ZOOM = 1.5
const KEY_PAN_PX = 60
/** Space between the fitted venue and the canvas edge. */
const FIT_PADDING_PX = 16

/**
 * Pan, zoom, hover and drawing for one seat map, independent of React. The
 * component passes DOM events in as plain numbers (CSS pixels relative to
 * the canvas), which keeps this class testable without a browser.
 *
 * Mouse: drag to pan, wheel to zoom around the pointer, hover for details.
 * Touch: one finger pans, two fingers pinch, a tap shows a seat's details.
 */
export class SeatMapController {
  private readonly store: SeatStore
  private style: DrawStyle
  private readonly onHover?: (seat: HoveredSeat | null) => void
  private readonly buckets: SeatBuckets
  private readonly frames: FrameScheduler
  private readonly unsubscribe: () => void

  private ctx: SeatCanvasContext | null = null
  private size: Size = { width: 0, height: 0 }
  private pixelRatio = 1
  private view: View = { scale: 1, tx: 0, ty: 0 }
  private fitted: View = { scale: 1, tx: 0, ty: 0 }
  /** Until the user pans or zooms, resizing refits the whole venue. */
  private userMoved = false
  private hovered = -1
  private readonly pointers = new Map<number, { x: number; y: number }>()
  private gestureTravel = 0
  private lastStats: DrawStats | null = null

  constructor(options: SeatMapControllerOptions) {
    this.store = options.store
    this.style = options.style
    this.onHover = options.onHover
    this.buckets = new SeatBuckets(this.store.size, this.store.tierCount)
    const draw = () => this.draw()
    this.frames = options.scheduler ? options.scheduler(draw) : new FrameScheduler(draw)
    this.unsubscribe = this.store.subscribe(() => this.requestDraw())
  }

  /** The 2D context to draw on, or null where canvas is unavailable (jsdom). */
  setContext(ctx: SeatCanvasContext | null) {
    this.ctx = ctx
    this.requestDraw()
  }

  setStyle(style: DrawStyle) {
    this.style = style
    this.requestDraw()
  }

  /** The canvas's CSS size changed (or the screen's pixel density). */
  resize(width: number, height: number, pixelRatio: number) {
    const previous = this.size
    this.size = { width, height }
    this.pixelRatio = pixelRatio
    this.fitted = fitView(this.store.bounds, this.size, this.store.spacing, FIT_PADDING_PX)
    if (!this.userMoved) {
      this.view = this.fitted
    } else {
      // Keep the same point in the middle of the canvas.
      this.view = panBy(this.view, (width - previous.width) / 2, (height - previous.height) / 2)
    }
    this.requestDraw()
  }

  getView(): View {
    return this.view
  }

  get stats(): DrawStats | null {
    return this.lastStats
  }

  requestDraw() {
    this.frames.schedule()
  }

  /** Draws now; normally called by the frame scheduler. */
  draw() {
    if (!this.ctx || this.size.width === 0 || this.size.height === 0) return
    this.lastStats = drawSeatMap(
      this.ctx,
      this.store,
      this.view,
      this.size,
      this.pixelRatio,
      this.style,
      this.buckets,
      this.hovered,
    )
  }

  // -------------------------------------------------------------------------
  // View changes
  // -------------------------------------------------------------------------

  fit() {
    this.userMoved = false
    this.setView(this.fitted)
  }

  /** Zoom around the centre of the canvas (buttons, keyboard). */
  zoomBy(factor: number) {
    this.zoomAround(factor, this.size.width / 2, this.size.height / 2)
  }

  zoomIn() {
    this.zoomBy(BUTTON_ZOOM)
  }

  zoomOut() {
    this.zoomBy(1 / BUTTON_ZOOM)
  }

  private zoomAround(factor: number, sx: number, sy: number) {
    this.userMoved = true
    this.setView(
      zoomAt(this.view, factor, sx, sy, this.fitted.scale * MIN_ZOOM, this.fitted.scale * MAX_ZOOM),
    )
  }

  private panBy(dx: number, dy: number) {
    this.userMoved = true
    this.setView(panBy(this.view, dx, dy))
  }

  private setView(view: View) {
    this.view = view
    // The tooltip points at a seat's old position; hide it until the next hover.
    this.setHovered(-1)
    this.requestDraw()
  }

  // -------------------------------------------------------------------------
  // Input
  // -------------------------------------------------------------------------

  wheel(deltaY: number, deltaMode: number, sx: number, sy: number) {
    this.zoomAround(wheelZoomFactor(deltaY, deltaMode), sx, sy)
  }

  pointerDown(id: number, sx: number, sy: number) {
    this.pointers.set(id, { x: sx, y: sy })
    if (this.pointers.size === 1) this.gestureTravel = 0
  }

  /** `hover` is true for a mouse moving without a button pressed. */
  pointerMove(id: number, sx: number, sy: number, hover: boolean) {
    const previous = this.pointers.get(id)
    if (!previous) {
      if (hover) this.hoverAt(sx, sy)
      return
    }

    if (this.pointers.size >= 2) {
      // Pinch: zoom by the change in finger distance around their midpoint,
      // and pan by the midpoint's movement.
      const other = [...this.pointers.entries()].find(([key]) => key !== id)?.[1]
      if (other) {
        const before = Math.hypot(previous.x - other.x, previous.y - other.y)
        const after = Math.hypot(sx - other.x, sy - other.y)
        const midX = (sx + other.x) / 2
        const midY = (sy + other.y) / 2
        if (before > 0) this.zoomAround(after / before, midX, midY)
        this.panBy((sx - previous.x) / 2, (sy - previous.y) / 2)
      }
    } else {
      this.panBy(sx - previous.x, sy - previous.y)
    }
    this.gestureTravel += Math.hypot(sx - previous.x, sy - previous.y)
    this.pointers.set(id, { x: sx, y: sy })
  }

  pointerUp(id: number, sx: number, sy: number) {
    const wasTap = this.pointers.size === 1 && this.gestureTravel < TAP_SLOP_PX
    this.pointers.delete(id)
    // A tap (touch, pen or a click without dragging) shows that seat's details.
    if (wasTap) this.hoverAt(sx, sy)
  }

  pointerCancel(id: number) {
    this.pointers.delete(id)
  }

  pointerLeave() {
    if (this.pointers.size === 0) this.setHovered(-1)
  }

  /** Keyboard control for the focused canvas; returns whether the key was used. */
  key(key: string): boolean {
    switch (key) {
      case '+':
      case '=':
        this.zoomIn()
        return true
      case '-':
      case '_':
        this.zoomOut()
        return true
      case '0':
        this.fit()
        return true
      case 'ArrowLeft':
        this.panBy(KEY_PAN_PX, 0)
        return true
      case 'ArrowRight':
        this.panBy(-KEY_PAN_PX, 0)
        return true
      case 'ArrowUp':
        this.panBy(0, KEY_PAN_PX)
        return true
      case 'ArrowDown':
        this.panBy(0, -KEY_PAN_PX)
        return true
      case 'Escape':
        this.setHovered(-1)
        return true
      default:
        return false
    }
  }

  /** The seat under a screen point, or -1. */
  seatAt(sx: number, sy: number): number {
    const world = screenToWorld(this.view, sx, sy)
    const radius = Math.max(
      this.store.spacing * SEAT_RADIUS_RATIO * 1.25,
      MIN_HIT_RADIUS_PX / this.view.scale,
    )
    return this.store.hitTest(world.x, world.y, radius)
  }

  private hoverAt(sx: number, sy: number) {
    this.setHovered(this.seatAt(sx, sy))
  }

  private setHovered(index: number) {
    if (index === this.hovered) return
    this.hovered = index
    this.requestDraw()
    if (!this.onHover) return
    if (index < 0) {
      this.onHover(null)
      return
    }
    const at = worldToScreen(this.view, this.store.x[index], this.store.y[index])
    this.onHover({ index, x: at.x, y: at.y })
  }

  destroy() {
    this.frames.cancel()
    this.unsubscribe()
    this.pointers.clear()
  }
}
