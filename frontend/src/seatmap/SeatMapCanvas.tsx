import { Maximize, ZoomIn, ZoomOut } from 'lucide-react'
import { type PointerEvent, useEffect, useRef, useState } from 'react'

import type { Schemas } from '@/api/client'
import { Button } from '@/components/ui/button'

import { createHeldPattern } from './renderer'
import { type HoveredSeat, SeatMapController } from './SeatMapController'
import type { SeatStore } from './SeatStore'
import { SeatTooltip } from './SeatTooltip'

interface SeatMapCanvasProps {
  store: SeatStore
  tiers: readonly Schemas['PriceTier'][]
  tierColors: readonly string[]
  /** Text alternative for the drawing (the seat summary). */
  label: string
}

/**
 * The seat map drawn on a canvas. React only owns the element, the zoom
 * buttons and the tooltip; drawing, pan and zoom live in SeatMapController,
 * which redraws from the SeatStore without re-rendering React.
 */
export function SeatMapCanvas({ store, tiers, tierColors, label }: SeatMapCanvasProps) {
  const containerRef = useRef<HTMLDivElement>(null)
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const controllerRef = useRef<SeatMapController | null>(null)
  const [hovered, setHovered] = useState<HoveredSeat | null>(null)
  const [width, setWidth] = useState(0)
  const [canDraw, setCanDraw] = useState(true)

  useEffect(() => {
    const canvas = canvasRef.current
    const container = containerRef.current
    if (!canvas || !container) return

    const controller = new SeatMapController({
      store,
      style: { tierColors, heldPattern: null },
      onHover: setHovered,
    })
    controllerRef.current = controller

    // Null in jsdom and in browsers with canvas disabled; the legend and the
    // summary still work, so the page says so instead of failing.
    const ctx = canvas.getContext('2d')
    if (ctx) {
      controller.setStyle({ tierColors, heldPattern: createHeldPattern(ctx) })
      controller.setContext(ctx)
    } else {
      setCanDraw(false)
    }

    const applySize = () => {
      // The canvas fills the container's padding box (inside the border).
      const width = container.clientWidth
      const height = container.clientHeight
      const ratio = window.devicePixelRatio || 1
      // The backing store has device pixels; drawing uses CSS pixels.
      canvas.width = Math.round(width * ratio)
      canvas.height = Math.round(height * ratio)
      controller.resize(width, height, ratio)
      // Resizing clears the canvas: draw now rather than show a blank frame.
      controller.draw()
      setWidth(width)
    }
    applySize()
    const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(applySize)
    observer?.observe(container)

    // React's wheel listener is passive, which cannot stop the page from
    // scrolling while the user zooms the map; attach our own.
    const onWheel = (e: WheelEvent) => {
      e.preventDefault()
      const rect = canvas.getBoundingClientRect()
      controller.wheel(e.deltaY, e.deltaMode, e.clientX - rect.left, e.clientY - rect.top)
    }
    canvas.addEventListener('wheel', onWheel, { passive: false })

    return () => {
      observer?.disconnect()
      canvas.removeEventListener('wheel', onWheel)
      controller.destroy()
      controllerRef.current = null
    }
  }, [store, tierColors])

  const point = (e: PointerEvent<HTMLCanvasElement>) => {
    const rect = e.currentTarget.getBoundingClientRect()
    return { x: e.clientX - rect.left, y: e.clientY - rect.top }
  }

  return (
    <div
      ref={containerRef}
      className="bg-muted/30 relative h-[60svh] max-h-[720px] min-h-80 w-full overflow-hidden rounded-xl border"
    >
      <canvas
        ref={canvasRef}
        role="img"
        aria-label={`Seat map. ${label}`}
        tabIndex={0}
        className="focus-visible:ring-ring/50 absolute inset-0 size-full cursor-grab touch-none outline-none focus-visible:ring-3 active:cursor-grabbing"
        onPointerDown={(e) => {
          e.currentTarget.setPointerCapture?.(e.pointerId)
          const p = point(e)
          controllerRef.current?.pointerDown(e.pointerId, p.x, p.y)
        }}
        onPointerMove={(e) => {
          const p = point(e)
          controllerRef.current?.pointerMove(e.pointerId, p.x, p.y, e.pointerType === 'mouse')
        }}
        onPointerUp={(e) => {
          const p = point(e)
          controllerRef.current?.pointerUp(e.pointerId, p.x, p.y)
        }}
        onPointerCancel={(e) => controllerRef.current?.pointerCancel(e.pointerId)}
        onPointerLeave={() => controllerRef.current?.pointerLeave()}
        onKeyDown={(e) => {
          if (controllerRef.current?.key(e.key)) e.preventDefault()
        }}
      />

      {!canDraw && (
        <p className="text-muted-foreground absolute inset-0 grid place-items-center p-6 text-center text-sm">
          This browser cannot draw the seat map. The summary lists what is available.
        </p>
      )}

      {hovered && (
        <SeatTooltip
          store={store}
          seat={hovered}
          tiers={tiers}
          tierColors={tierColors}
          width={width}
        />
      )}

      <div className="absolute top-2 right-2 flex flex-col gap-1">
        <Button
          variant="outline"
          size="icon"
          aria-label="Zoom in"
          onClick={() => controllerRef.current?.zoomIn()}
        >
          <ZoomIn aria-hidden />
        </Button>
        <Button
          variant="outline"
          size="icon"
          aria-label="Zoom out"
          onClick={() => controllerRef.current?.zoomOut()}
        >
          <ZoomOut aria-hidden />
        </Button>
        <Button
          variant="outline"
          size="icon"
          aria-label="Fit to screen"
          onClick={() => controllerRef.current?.fit()}
        >
          <Maximize aria-hidden />
        </Button>
      </div>
    </div>
  )
}
