import { describe, expect, it, vi } from 'vitest'

import { gridStore } from '@/test/seats'

import type { SeatCanvasContext } from './renderer'
import { FrameScheduler, type HoveredSeat, SeatMapController } from './SeatMapController'
import { MAX_ZOOM, MIN_ZOOM, worldToScreen } from './viewport'

/** A requestAnimationFrame stand-in that runs frames when the test says so. */
function manualFrames() {
  let queue: (() => void)[] = []
  return {
    request: (cb: () => void) => {
      queue.push(cb)
      return queue.length
    },
    cancel: () => {
      queue = []
    },
    runFrame: () => {
      const callbacks = queue
      queue = []
      for (const cb of callbacks) cb()
    },
    get pending() {
      return queue.length
    },
  }
}

function setup() {
  const store = gridStore({ cols: 10, rows: 10, spacing: 10 })
  store.applySnapshot('A'.repeat(100), new Array<number>(100).fill(0))
  const frames = manualFrames()
  const hovers: (HoveredSeat | null)[] = []
  const controller = new SeatMapController({
    store,
    style: { tierColors: ['#2563eb'], heldPattern: null },
    onHover: (seat) => hovers.push(seat),
    scheduler: (draw) => new FrameScheduler(draw, frames.request, frames.cancel),
  })
  // Drawing itself is tested in renderer.test.ts; here only "when" matters.
  const draws = vi.spyOn(controller, 'draw').mockImplementation(() => undefined)
  controller.setContext({} as SeatCanvasContext)
  controller.resize(400, 400, 2)
  frames.runFrame()
  draws.mockClear()
  return { store, frames, controller, draws, hovers }
}

describe('FrameScheduler', () => {
  it('runs the callback once per frame however often it is scheduled', () => {
    const frames = manualFrames()
    const callback = vi.fn()
    const scheduler = new FrameScheduler(callback, frames.request, frames.cancel)
    scheduler.schedule()
    scheduler.schedule()
    scheduler.schedule()
    expect(frames.pending).toBe(1)
    frames.runFrame()
    expect(callback).toHaveBeenCalledTimes(1)
    scheduler.schedule()
    frames.runFrame()
    expect(callback).toHaveBeenCalledTimes(2)
  })

  it('can be cancelled', () => {
    const frames = manualFrames()
    const callback = vi.fn()
    const scheduler = new FrameScheduler(callback, frames.request, frames.cancel)
    scheduler.schedule()
    scheduler.cancel()
    frames.runFrame()
    expect(callback).not.toHaveBeenCalled()
  })
})

describe('SeatMapController', () => {
  it('redraws once per frame for many store changes', () => {
    const { store, frames, draws } = setup()
    for (let v = 1; v <= 50; v++) store.applyChanges([[v % 100, v % 2 ? 'H' : 'A', v]])
    expect(draws).not.toHaveBeenCalled()
    frames.runFrame()
    expect(draws).toHaveBeenCalledTimes(1)
  })

  it('fits the venue on the first resize and keeps the centre afterwards', () => {
    const { controller, store } = setup()
    const view = controller.getView()
    // The middle of the venue (45, 45) is in the middle of the canvas.
    const middle = worldToScreen(view, 45, 45)
    expect(middle.x).toBeCloseTo(200)
    expect(middle.y).toBeCloseTo(200)

    controller.zoomIn()
    controller.resize(600, 400, 2)
    const centre = worldToScreen(controller.getView(), 45, 45)
    expect(centre.x).toBeCloseTo(300)
    expect(centre.y).toBeCloseTo(200)
    expect(store.size).toBe(100)
  })

  it('zooms within limits and fits again', () => {
    const { controller } = setup()
    const fitted = controller.getView().scale
    for (let i = 0; i < 30; i++) controller.zoomIn()
    expect(controller.getView().scale).toBeCloseTo(fitted * MAX_ZOOM)
    for (let i = 0; i < 60; i++) controller.zoomOut()
    expect(controller.getView().scale).toBeCloseTo(fitted * MIN_ZOOM)
    controller.fit()
    expect(controller.getView().scale).toBe(fitted)
  })

  it('zooms around the pointer with the wheel', () => {
    const { controller } = setup()
    const seat = worldToScreen(controller.getView(), 0, 0)
    controller.wheel(-200, 0, seat.x, seat.y)
    const after = worldToScreen(controller.getView(), 0, 0)
    expect(after.x).toBeCloseTo(seat.x)
    expect(after.y).toBeCloseTo(seat.y)
    expect(controller.getView().scale).toBeGreaterThan(1)
  })

  it('pans by dragging', () => {
    const { controller, frames, draws } = setup()
    const before = controller.getView()
    controller.pointerDown(1, 100, 100)
    controller.pointerMove(1, 130, 90, false)
    controller.pointerMove(1, 150, 80, false)
    controller.pointerUp(1, 150, 80)
    const after = controller.getView()
    expect(after.tx - before.tx).toBe(50)
    expect(after.ty - before.ty).toBe(-20)
    frames.runFrame()
    expect(draws).toHaveBeenCalledTimes(1)
  })

  it('pinches to zoom with two pointers', () => {
    const { controller } = setup()
    const before = controller.getView().scale
    controller.pointerDown(1, 150, 200)
    controller.pointerDown(2, 250, 200)
    controller.pointerMove(2, 350, 200, false) // fingers twice as far apart
    expect(controller.getView().scale).toBeCloseTo(before * 2)
  })

  it('reports the seat under a hovering mouse, once per seat', () => {
    const { controller, hovers } = setup()
    const view = controller.getView()
    const seat = worldToScreen(view, 30, 40) // seat index 43
    controller.pointerMove(99, seat.x, seat.y, true)
    controller.pointerMove(99, seat.x + 1, seat.y + 1, true)
    expect(hovers).toEqual([{ index: 43, x: seat.x, y: seat.y }])

    controller.pointerLeave()
    expect(hovers.at(-1)).toBeNull()
  })

  it('shows a seat on tap but not after a drag', () => {
    const { controller, hovers } = setup()
    const seat = worldToScreen(controller.getView(), 0, 0)
    controller.pointerDown(1, seat.x, seat.y)
    controller.pointerUp(1, seat.x + 2, seat.y)
    expect(hovers.at(-1)?.index).toBe(0)

    hovers.length = 0
    controller.pointerDown(1, seat.x, seat.y)
    controller.pointerMove(1, seat.x + 40, seat.y, false)
    controller.pointerUp(1, seat.x + 40, seat.y)
    // The drag hid the tooltip (the seat moved) and did not open a new one.
    expect(hovers).toEqual([null])
  })

  it('answers the keyboard', () => {
    const { controller } = setup()
    const fitted = controller.getView()
    expect(controller.key('+')).toBe(true)
    expect(controller.getView().scale).toBeGreaterThan(fitted.scale)
    expect(controller.key('ArrowLeft')).toBe(true)
    expect(controller.key('0')).toBe(true)
    expect(controller.getView()).toEqual(fitted)
    expect(controller.key('a')).toBe(false)
  })

  it('does not draw without a context and stops listening when destroyed', () => {
    const { controller, store, frames, draws } = setup()
    controller.setContext(null)
    draws.mockRestore()
    expect(() => controller.draw()).not.toThrow()
    expect(controller.stats).toBeNull()

    const spy = vi.spyOn(controller, 'draw').mockImplementation(() => undefined)
    controller.destroy()
    store.applyChanges([[0, 'S', 9]])
    frames.runFrame()
    expect(spy).not.toHaveBeenCalled()
  })
})
