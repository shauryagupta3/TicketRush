/**
 * Pan and zoom as plain numbers: a layout point (x, y) is drawn at
 * (x · scale + tx, y · scale + ty) CSS pixels on the canvas. Every function
 * returns a new view, so they are easy to test and to reason about.
 */
export interface View {
  scale: number
  tx: number
  ty: number
}

export interface Size {
  width: number
  height: number
}

export interface Bounds {
  minX: number
  minY: number
  maxX: number
  maxY: number
}

/** How far the user may zoom in, relative to the fitted view. */
export const MAX_ZOOM = 40
/** How far the user may zoom out, relative to the fitted view. */
export const MIN_ZOOM = 0.5

/**
 * The view that shows all of `bounds` centred in `size`, with `margin`
 * layout units of space around it (room for the seats' own radius) and
 * `paddingPx` CSS pixels between the venue and the canvas edge, so the
 * outermost seats do not touch the frame (checked against the 20,000-seat
 * stadium, whose fan otherwise met the border on three sides).
 */
export function fitView(bounds: Bounds, size: Size, margin: number, paddingPx = 0): View {
  const width = bounds.maxX - bounds.minX + 2 * margin
  const height = bounds.maxY - bounds.minY + 2 * margin
  // Never pad away more than a quarter of the canvas on either axis.
  const padX = Math.min(paddingPx, size.width / 4)
  const padY = Math.min(paddingPx, size.height / 4)
  if (size.width <= 0 || size.height <= 0 || width <= 0 || height <= 0) {
    return { scale: 1, tx: 0, ty: 0 }
  }
  const scale = Math.min((size.width - 2 * padX) / width, (size.height - 2 * padY) / height)
  const centreX = (bounds.minX + bounds.maxX) / 2
  const centreY = (bounds.minY + bounds.maxY) / 2
  return {
    scale,
    tx: size.width / 2 - centreX * scale,
    ty: size.height / 2 - centreY * scale,
  }
}

/**
 * Zooms by `factor` around the screen point (sx, sy), which stays under the
 * pointer, keeping the scale within [minScale, maxScale].
 */
export function zoomAt(
  view: View,
  factor: number,
  sx: number,
  sy: number,
  minScale: number,
  maxScale: number,
): View {
  const scale = Math.min(maxScale, Math.max(minScale, view.scale * factor))
  const applied = scale / view.scale
  return {
    scale,
    tx: sx - (sx - view.tx) * applied,
    ty: sy - (sy - view.ty) * applied,
  }
}

export function panBy(view: View, dx: number, dy: number): View {
  return { scale: view.scale, tx: view.tx + dx, ty: view.ty + dy }
}

export function screenToWorld(view: View, sx: number, sy: number): { x: number; y: number } {
  return { x: (sx - view.tx) / view.scale, y: (sy - view.ty) / view.scale }
}

export function worldToScreen(view: View, x: number, y: number): { x: number; y: number } {
  return { x: x * view.scale + view.tx, y: y * view.scale + view.ty }
}

/** Zoom factor for one wheel event: smooth for trackpads, steady for mice. */
export function wheelZoomFactor(deltaY: number, deltaMode: number): number {
  // deltaMode 1 = lines, 2 = pages; convert to pixels first.
  const pixels = deltaMode === 1 ? deltaY * 16 : deltaMode === 2 ? deltaY * 400 : deltaY
  return Math.exp(-Math.max(-100, Math.min(100, pixels)) * 0.002)
}
