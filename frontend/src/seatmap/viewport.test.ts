import { describe, expect, it } from 'vitest'

import { fitView, panBy, screenToWorld, wheelZoomFactor, worldToScreen, zoomAt } from './viewport'

describe('fitView', () => {
  it('fits the bounds plus margin and centres them', () => {
    // 100 × 50 units plus a margin of 10 on each side is 120 × 70.
    const view = fitView({ minX: 0, minY: 0, maxX: 100, maxY: 50 }, { width: 600, height: 600 }, 10)
    expect(view.scale).toBe(5) // limited by the width: 600 / 120
    expect(worldToScreen(view, 50, 25)).toEqual({ x: 300, y: 300 })
    expect(worldToScreen(view, -10, 25).x).toBe(0)
    expect(worldToScreen(view, 110, 25).x).toBe(600)
  })

  it('is limited by the height for a wide canvas', () => {
    const view = fitView(
      { minX: 0, minY: 0, maxX: 100, maxY: 100 },
      { width: 1000, height: 200 },
      0,
    )
    expect(view.scale).toBe(2)
    expect(worldToScreen(view, 50, 50)).toEqual({ x: 500, y: 100 })
  })

  it('keeps a padding in pixels between the venue and the canvas edge', () => {
    // 600 px minus 20 px each side leaves 560 px for 120 units.
    const view = fitView(
      { minX: 0, minY: 0, maxX: 100, maxY: 50 },
      { width: 600, height: 600 },
      10,
      20,
    )
    expect(view.scale).toBeCloseTo(560 / 120)
    expect(worldToScreen(view, -10, 25).x).toBeCloseTo(20)
    expect(worldToScreen(view, 110, 25).x).toBeCloseTo(580)
    expect(worldToScreen(view, 50, 25)).toEqual({ x: 300, y: 300 })
  })

  it('never pads away more than a quarter of a small canvas', () => {
    const view = fitView(
      { minX: 0, minY: 0, maxX: 100, maxY: 100 },
      { width: 40, height: 40 },
      0,
      100,
    )
    expect(view.scale).toBeCloseTo(20 / 100)
  })

  it('returns an identity view for an empty canvas', () => {
    expect(fitView({ minX: 0, minY: 0, maxX: 10, maxY: 10 }, { width: 0, height: 0 }, 1)).toEqual({
      scale: 1,
      tx: 0,
      ty: 0,
    })
  })
})

describe('zoomAt', () => {
  it('keeps the point under the pointer in place', () => {
    const view = { scale: 2, tx: 10, ty: 20 }
    const before = screenToWorld(view, 150, 80)
    const zoomed = zoomAt(view, 3, 150, 80, 0.1, 100)
    expect(zoomed.scale).toBe(6)
    const after = worldToScreen(zoomed, before.x, before.y)
    expect(after.x).toBeCloseTo(150)
    expect(after.y).toBeCloseTo(80)
  })

  it('stays within the zoom limits', () => {
    const view = { scale: 2, tx: 0, ty: 0 }
    expect(zoomAt(view, 100, 0, 0, 1, 8).scale).toBe(8)
    expect(zoomAt(view, 0.01, 0, 0, 1, 8).scale).toBe(1)
  })
})

describe('panBy and coordinates', () => {
  it('moves the view and converts both ways', () => {
    const view = panBy({ scale: 4, tx: 0, ty: 0 }, 20, -8)
    expect(worldToScreen(view, 5, 5)).toEqual({ x: 40, y: 12 })
    expect(screenToWorld(view, 40, 12)).toEqual({ x: 5, y: 5 })
  })
})

describe('wheelZoomFactor', () => {
  it('zooms in when scrolling up and out when scrolling down', () => {
    expect(wheelZoomFactor(-100, 0)).toBeGreaterThan(1)
    expect(wheelZoomFactor(100, 0)).toBeLessThan(1)
    expect(wheelZoomFactor(100, 0) * wheelZoomFactor(-100, 0)).toBeCloseTo(1)
  })

  it('treats lines and pages like pixels and caps huge steps', () => {
    expect(wheelZoomFactor(3, 1)).toBeCloseTo(wheelZoomFactor(48, 0))
    expect(wheelZoomFactor(10, 2)).toBe(wheelZoomFactor(10_000, 0))
  })
})
