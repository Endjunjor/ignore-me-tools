<script setup lang="ts">
import { ref, shallowRef, shallowReactive, reactive, computed, triggerRef, watch, onMounted, onUnmounted, type ComponentPublicInstance } from 'vue'
import * as pdfjsLib from 'pdfjs-dist'
import type { PDFDocumentProxy } from 'pdfjs-dist'
import workerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import { PDFDocument, StandardFonts, rgb, degrees, type PDFFont, type PDFPage, type PDFImage } from 'pdf-lib'

function setPageTitle(title: string) {

    document.title = `${title} | Ignore Me Tools`
}
setPageTitle('PDF Workbench')

// The worker is bundled with the site: files and libraries never come from or go to a third party
pdfjsLib.GlobalWorkerOptions.workerSrc = workerUrl

type Rect = { x: number, y: number, w: number, h: number }
type Point = [number, number]
type PdfSource = { kind: 'pdf', name: string, bytes: Uint8Array, doc: PDFDocumentProxy, lib: PDFDocument | null }
type ImageSource = { kind: 'image', name: string, canvas: HTMLCanvasElement, embedType: 'png' | 'jpg', embedBytes: ArrayBuffer }
type Entry = {
    id: string, src: string, kind: 'pdf' | 'image', index: number,
    wPt: number, hPt: number, rot: number, rects: Rect[],
    baseThumb?: HTMLCanvasElement, thumb?: HTMLCanvasElement, thumbPending?: boolean,
}

const sources = new Map<string, PdfSource | ImageSource>()
const entries = shallowRef<Entry[]>([])   // ordered pages; holds canvases and pdf.js objects, so not deeply reactive
let nextId = 1

const source = (e: Entry) => sources.get(e.src)!
const pageCount = computed(() => `${entries.value.length} page${entries.value.length === 1 ? '' : 's'}`)

const outName = ref('combined.pdf')
const loadStatus = ref('')
const loadError = ref(false)
const exportStatus = ref('')
const exportError = ref(false)
const exporting = ref(false)
const findText = ref('')
const findCase = ref(false)
const findStatus = ref('')
const over = ref(false)


/*
|--------------------------------------------------------------------------
| Watermark settings, remembered on this device
|--------------------------------------------------------------------------
*/

const wm = reactive({ on: false, text: 'CONFIDENTIAL', layout: 'center', color: '#c2352b', size: 64, opacity: 25, angle: 45 })
const layouts = [
    { value: 'center', label: 'Center' },
    { value: 'tiled', label: 'Tiled' },
    { value: 'top', label: 'Top' },
    { value: 'bottom', label: 'Bottom' },
]

try {
    Object.assign(wm, JSON.parse(localStorage.getItem('pdf-watermark') || '{}'))
} catch { /* ignore broken saved settings */ }

let wmFont: PDFFont | null = null   // Helvetica Bold, measures the text the same way the download does
PDFDocument.create().then(async d => { wmFont = await d.embedFont(StandardFonts.HelveticaBold) })

let wmTimer: ReturnType<typeof setTimeout> | undefined
watch(wm, () => {
    try { localStorage.setItem('pdf-watermark', JSON.stringify(wm)) } catch { /* storage full or blocked */ }
    clearTimeout(wmTimer)
    wmTimer = setTimeout(refreshAllThumbs, 60)
})
watch(() => [wm.text, wm.layout, wm.color, wm.size, wm.opacity, wm.angle], () => { wm.on = true })


/*
|--------------------------------------------------------------------------
| Geometry and drawing
|--------------------------------------------------------------------------
*/

const norm = (a: number) => ((a % 360) + 360) % 360

function rotateCanvas(src: HTMLCanvasElement, r: number) {
    r = norm(r)
    if (!r) return src
    const c = document.createElement('canvas')
    const swap = r % 180 !== 0
    c.width = swap ? src.height : src.width
    c.height = swap ? src.width : src.height
    const x = c.getContext('2d')!
    x.translate(c.width / 2, c.height / 2)
    x.rotate(r * Math.PI / 180)
    x.drawImage(src, -src.width / 2, -src.height / 2)
    return c
}

function copyCanvas(src: HTMLCanvasElement) {
    const c = document.createElement('canvas')
    c.width = src.width
    c.height = src.height
    c.getContext('2d')!.drawImage(src, 0, 0)
    return c
}

// Rects are stored normalized (0..1) in the page's base orientation, before the user's rotation
function baseToDisp([x, y]: Point, r: number): Point {
    switch (norm(r)) {
        case 90: return [1 - y, x]
        case 180: return [1 - x, 1 - y]
        case 270: return [y, 1 - x]
        default: return [x, y]
    }
}

function dispToBase([u, v]: Point, r: number): Point {
    switch (norm(r)) {
        case 90: return [v, 1 - u]
        case 180: return [1 - u, 1 - v]
        case 270: return [1 - v, u]
        default: return [u, v]
    }
}

function mapRect(rect: Rect, r: number, fn: (p: Point, r: number) => Point): Rect {
    const a = fn([rect.x, rect.y], r), b = fn([rect.x + rect.w, rect.y + rect.h], r)
    return { x: Math.min(a[0], b[0]), y: Math.min(a[1], b[1]), w: Math.abs(a[0] - b[0]), h: Math.abs(a[1] - b[1]) }
}

function burnRects(canvas: HTMLCanvasElement, rects: Rect[]) {
    const ctx = canvas.getContext('2d')!
    ctx.fillStyle = '#000'
    for (const r of rects) ctx.fillRect(r.x * canvas.width, r.y * canvas.height, r.w * canvas.width, r.h * canvas.height)
}

const dispSize = (e: Entry): Point => norm(e.rot) % 180 ? [e.hPt, e.wPt] : [e.wPt, e.hPt]

function hexToRgb(hex: string) {
    const n = parseInt(hex.slice(1), 16)
    return [(n >> 16 & 255) / 255, (n >> 8 & 255) / 255, (n & 255) / 255] as const
}

function wmTextWidth(size: number) {
    try {
        return wmFont!.widthOfTextAtSize(wm.text, size)
    } catch {
        const c = document.createElement('canvas').getContext('2d')!
        c.font = `bold ${size}px Helvetica, Arial, sans-serif`
        return c.measureText(wm.text).width
    }
}

// Watermark anchor points (text centers) in display space: points, origin top-left, y down
function wmPoints(dw: number, dh: number, tw: number, size: number): Point[] {
    if (wm.layout === 'top') return [[dw / 2, size * 1.1]]
    if (wm.layout === 'bottom') return [[dw / 2, dh - size * 1.1]]
    if (wm.layout === 'tiled') {
        const sx = tw + size * 2.5, sy = size * 4, pts: Point[] = []
        let row = 0
        for (let y = -dh * 0.3; y < dh * 1.3; y += sy, row++)
            for (let x = -dw * 0.3 + (row % 2 ? sx / 2 : 0); x < dw * 1.3; x += sx) pts.push([x, y])
        return pts
    }
    return [[dw / 2, dh / 2]]
}

function drawWmCanvas(canvas: HTMLCanvasElement, dw: number, dh: number) {
    if (!wm.on || !wm.text.trim()) return
    const k = canvas.width / dw
    const ctx = canvas.getContext('2d')!
    ctx.save()
    ctx.globalAlpha = wm.opacity / 100
    ctx.fillStyle = wm.color
    ctx.font = `bold ${wm.size * k}px Helvetica, Arial, sans-serif`
    ctx.textAlign = 'center'
    ctx.textBaseline = 'middle'
    for (const [x, y] of wmPoints(dw, dh, wmTextWidth(wm.size), wm.size)) {
        ctx.save()
        ctx.translate(x * k, y * k)
        ctx.rotate(-wm.angle * Math.PI / 180)
        ctx.fillText(wm.text, 0, 0)
        ctx.restore()
    }
    ctx.restore()
}

function drawWmPdf(page: PDFPage, font: PDFFont) {
    const box = page.getCropBox()
    const R = norm(page.getRotation().angle)
    const W = box.width, H = box.height
    const [dw, dh] = R % 180 ? [H, W] : [W, H]
    const size = wm.size, tw = font.widthOfTextAtSize(wm.text, size), capH = size * 0.7
    const angle = wm.angle + R, a = angle * Math.PI / 180
    const [r, g, b] = hexToRgb(wm.color)
    for (const [dx, dy] of wmPoints(dw, dh, tw, size)) {
        let x, y
        if (R === 90) { x = dy; y = dx }
        else if (R === 180) { x = W - dx; y = dy }
        else if (R === 270) { x = W - dy; y = H - dx }
        else { x = dx; y = H - dy }
        const ox = x - (tw / 2 * Math.cos(a) - capH / 2 * Math.sin(a))
        const oy = y - (tw / 2 * Math.sin(a) + capH / 2 * Math.cos(a))
        page.drawText(wm.text, { x: box.x + ox, y: box.y + oy, size, font, color: rgb(r, g, b), opacity: wm.opacity / 100, rotate: degrees(angle) })
    }
}

// Render a page at its base orientation; scale is pixels per point
async function renderBase(e: Entry, scale: number) {
    const src = source(e)
    const c = document.createElement('canvas')
    if (src.kind === 'pdf') {
        const page = await src.doc.getPage(e.index + 1)
        const vp = page.getViewport({ scale })
        c.width = Math.max(1, Math.round(vp.width))
        c.height = Math.max(1, Math.round(vp.height))
        await page.render({ canvas: c, viewport: vp }).promise
    } else {
        c.width = Math.max(1, Math.round(e.wPt * scale))
        c.height = Math.max(1, Math.round(e.hPt * scale))
        const ctx = c.getContext('2d')!
        ctx.fillStyle = '#fff'
        ctx.fillRect(0, 0, c.width, c.height)
        ctx.drawImage(src.canvas, 0, 0, c.width, c.height)
    }
    return c
}

function canvasBytes(c: HTMLCanvasElement, type: 'png' | 'jpg') {
    return new Promise<ArrayBuffer>((resolve, reject) => c.toBlob(
        b => b ? b.arrayBuffer().then(resolve) : reject(new Error('Could not encode image')),
        type === 'png' ? 'image/png' : 'image/jpeg', 0.92))
}


/*
|--------------------------------------------------------------------------
| Adding files
|--------------------------------------------------------------------------
*/

async function addFiles(files: File[]) {
    loadError.value = false
    const errors: string[] = []
    for (const f of files) {
        loadStatus.value = `Reading ${f.name}…`
        try {
            if (f.type === 'application/pdf' || /\.pdf$/i.test(f.name)) await addPdf(new Uint8Array(await f.arrayBuffer()), f.name)
            else if (f.type.startsWith('image/') || /\.(jpe?g|png|webp|gif|bmp)$/i.test(f.name)) await addImage(f)
            else errors.push(`${f.name}: not a PDF or image`)
        } catch (err) {
            console.error(err)
            const e = err as Error
            errors.push(e?.name === 'PasswordException'
                ? `${f.name}: password-protected PDFs can't be opened`
                : `${f.name}: couldn't be read (${e?.message || err})`)
        }
    }
    loadStatus.value = errors.join(' · ')
    loadError.value = errors.length > 0
    if (outName.value === 'combined.pdf' && entries.value.length && files.length === 1 && sources.size === 1) {
        outName.value = files[0]!.name.replace(/\.[^.]+$/, '') + '-edited.pdf'
    }
}

async function addPdf(bytes: Uint8Array, name: string) {
    const doc = await pdfjsLib.getDocument({ data: bytes.slice() }).promise
    const srcId = 's' + nextId++
    sources.set(srcId, { kind: 'pdf', name, bytes, doc, lib: null })
    for (let i = 0; i < doc.numPages; i++) {
        const vp = (await doc.getPage(i + 1)).getViewport({ scale: 1 })
        entries.value.push({ id: 'p' + nextId++, src: srcId, kind: 'pdf', index: i, wPt: vp.width, hPt: vp.height, rot: 0, rects: [] })
    }
    refresh()
}

async function addImage(file: File) {
    const url = URL.createObjectURL(file)
    const img = new Image()
    img.src = url
    try {
        await img.decode()
    } catch {
        throw new Error('this image format is not supported by your browser')
    } finally {
        URL.revokeObjectURL(url)
    }
    // Cap very large photos so the browser doesn't run out of memory
    const cap = 5000, s = Math.min(1, cap / Math.max(img.naturalWidth, img.naturalHeight))
    const c = document.createElement('canvas')
    c.width = Math.round(img.naturalWidth * s)
    c.height = Math.round(img.naturalHeight * s)
    const ctx = c.getContext('2d')!
    const type = file.type === 'image/jpeg' ? 'jpg' : 'png'
    if (type === 'jpg') {
        ctx.fillStyle = '#fff'
        ctx.fillRect(0, 0, c.width, c.height)
    }
    ctx.drawImage(img, 0, 0, c.width, c.height)
    const srcId = 's' + nextId++
    sources.set(srcId, { kind: 'image', name: file.name, canvas: c, embedType: type, embedBytes: await canvasBytes(c, type) })
    // Page size: fit the image inside an A4 sheet in its own orientation
    const long = Math.max(c.width, c.height), short = Math.min(c.width, c.height)
    const k = Math.min(842 / long, 595 / short)
    entries.value.push({ id: 'p' + nextId++, src: srcId, kind: 'image', index: 0, wPt: c.width * k, hPt: c.height * k, rot: 0, rects: [] })
    refresh()
}

function pickFiles(event: Event) {
    const input = event.target as HTMLInputElement
    addFiles(Array.from(input.files ?? []))
    input.value = ''
}


/*
|--------------------------------------------------------------------------
| Thumbnails
|--------------------------------------------------------------------------
*/

let thumbQueue = Promise.resolve()

function ensureThumb(e: Entry) {
    if (e.thumb || e.thumbPending) return
    if (e.baseThumb) return composeThumb(e)
    e.thumbPending = true
    thumbQueue = thumbQueue.then(async () => {
        if (!entries.value.includes(e)) return
        const scale = (200 * (window.devicePixelRatio || 1)) / Math.max(e.wPt, e.hPt)
        e.baseThumb = await renderBase(e, scale)
        composeThumb(e)
    }).catch(err => console.error(err))
}

function composeThumb(e: Entry, update = true) {
    if (!e.baseThumb) return
    const c = copyCanvas(e.baseThumb)
    burnRects(c, e.rects)
    const d = rotateCanvas(c, e.rot)
    const [dw, dh] = dispSize(e)
    drawWmCanvas(d, dw, dh)
    e.thumb = d
    if (update) triggerRef(entries)
}

function refreshAllThumbs() {
    entries.value.forEach(e => composeThumb(e, false))
    triggerRef(entries)
}

// After any change to the page list: redraw, and start thumbnails for new pages
function refresh() {
    triggerRef(entries)
    entries.value.forEach(ensureThumb)
}

function placeCanvas(el: Element | ComponentPublicInstance | null, canvas?: HTMLCanvasElement) {
    if (el instanceof HTMLElement && canvas && el.firstChild !== canvas) el.replaceChildren(canvas)
}

function label(e: Entry) {
    const src = source(e)
    return src.kind === 'pdf' ? `${src.name} · p${e.index + 1}` : src.name
}


/*
|--------------------------------------------------------------------------
| Page grid
|--------------------------------------------------------------------------
*/

const tools = [
    { act: 'left', label: 'Move earlier', svg: '<path d="M10 3 5 8l5 5"/>' },
    { act: 'right', label: 'Move later', svg: '<path d="m6 3 5 5-5 5"/>' },
    { act: 'rotate', label: 'Rotate right', svg: '<path d="M13 8a5 5 0 1 1-1.6-3.7"/><path d="M13 2v3h-3"/>' },
    { act: 'dup', label: 'Duplicate', svg: '<rect x="5" y="5" width="8" height="8" rx="1"/><path d="M3 10V4a1 1 0 0 1 1-1h6"/>' },
    { act: 'redact', label: 'Black out', svg: '<rect x="2" y="6" width="12" height="4" fill="currentColor"/><path d="M2 3h8M2 13h10"/>' },
    { act: 'del', label: 'Remove', svg: '<path d="M3 4h10M6 4V2.5h4V4M4.5 4l.7 9.5h5.6l.7-9.5"/>' },
]

function act(name: string, e: Entry) {
    const list = entries.value, i = list.indexOf(e)
    switch (name) {
        case 'left':
            if (i > 0) { list.splice(i, 1); list.splice(i - 1, 0, e) }
            break
        case 'right':
            if (i < list.length - 1) { list.splice(i, 1); list.splice(i + 1, 0, e) }
            break
        case 'rotate':
            e.rot = norm(e.rot + 90)
            composeThumb(e)
            return
        case 'dup':
            list.splice(i + 1, 0, { ...e, id: 'p' + nextId++, rects: e.rects.map(r => ({ ...r })), thumb: undefined, thumbPending: false })
            break
        case 'del':
            list.splice(i, 1)
            break
        case 'redact':
            openEditor(e)
            return
    }
    refresh()
}

// Drag pages to reorder
const dragId = ref<string | null>(null)
const dropMark = ref<{ id: string, after: boolean } | null>(null)

function cardDragStart(ev: DragEvent, e: Entry) {
    dragId.value = e.id
    ev.dataTransfer!.effectAllowed = 'move'
    ev.dataTransfer!.setData('text/plain', e.id)
}

function cardDragOver(ev: DragEvent, e: Entry) {
    if (!dragId.value) return
    ev.preventDefault()
    if (e.id === dragId.value) {
        dropMark.value = null
        return
    }
    const r = (ev.currentTarget as HTMLElement).getBoundingClientRect()
    dropMark.value = { id: e.id, after: ev.clientX > r.left + r.width / 2 }
}

function cardDrop(ev: DragEvent) {
    if (!dragId.value) return
    ev.preventDefault()
    const mark = dropMark.value
    if (mark) {
        const list = entries.value
        const [moved] = list.splice(list.findIndex(e => e.id === dragId.value), 1)
        let to = list.findIndex(e => e.id === mark.id)
        if (mark.after) to++
        list.splice(to, 0, moved!)
        refresh()
    }
}

function cardDragEnd() {
    dragId.value = null
    dropMark.value = null
}

// Files dropped anywhere on the page
function windowDragOver(ev: DragEvent) {
    if (dragId.value || !ev.dataTransfer?.types.includes('Files')) return
    ev.preventDefault()
    over.value = true
}

function windowDragLeave(ev: DragEvent) {
    if (!ev.relatedTarget) over.value = false
}

function windowDrop(ev: DragEvent) {
    if (dragId.value || !ev.dataTransfer?.files.length) return
    ev.preventDefault()
    over.value = false
    addFiles(Array.from(ev.dataTransfer.files))
}

onMounted(() => {
    window.addEventListener('dragover', windowDragOver)
    window.addEventListener('dragleave', windowDragLeave)
    window.addEventListener('drop', windowDrop)
})

onUnmounted(() => {
    window.removeEventListener('dragover', windowDragOver)
    window.removeEventListener('dragleave', windowDragLeave)
    window.removeEventListener('drop', windowDrop)
    sources.forEach(s => { if (s.kind === 'pdf') s.doc.loadingTask.destroy() })
})

const clearArmed = ref(false)

function clearAll() {
    if (!clearArmed.value) {
        clearArmed.value = true
        setTimeout(() => { clearArmed.value = false }, 3000)
        return
    }
    clearArmed.value = false
    sources.forEach(s => { if (s.kind === 'pdf') s.doc.loadingTask.destroy() })
    sources.clear()
    entries.value = []
}


/*
|--------------------------------------------------------------------------
| Find and black out
|--------------------------------------------------------------------------
*/

async function findRects(e: Entry, query: string, matchCase: boolean) {
    const src = source(e)
    if (src.kind !== 'pdf' || !query) return []
    const page = await src.doc.getPage(e.index + 1)
    const vp = page.getViewport({ scale: 1 })
    const tc = await page.getTextContent()
    const q = matchCase ? query : query.toLowerCase()
    const out: Rect[] = []
    for (const it of tc.items) {
        if (!('str' in it) || !it.str) continue
        const s = matchCase ? it.str : it.str.toLowerCase()
        let pos = s.indexOf(q)
        while (pos !== -1) {
            const [a, b, c, d, tx, ty] = it.transform as [number, number, number, number, number, number]
            const h = Math.hypot(c, d) || it.height || 10
            const ang = Math.atan2(b, a), ux = Math.cos(ang), uy = Math.sin(ang), vx = -uy, vy = ux
            const s0 = it.width * pos / it.str.length, s1 = it.width * (pos + q.length) / it.str.length
            const pts = ([[s0, -0.28 * h], [s1, -0.28 * h], [s0, h * 1.02], [s1, h * 1.02]] as Point[])
                .map(([p, t]) => vp.convertToViewportPoint(tx + ux * p + vx * t, ty + uy * p + vy * t) as Point)
            const xs = pts.map(p => p[0]), ys = pts.map(p => p[1])
            const pad = 1
            const x0 = Math.min(...xs) - pad, y0 = Math.min(...ys) - pad, x1 = Math.max(...xs) + pad, y1 = Math.max(...ys) + pad
            out.push({ x: x0 / vp.width, y: y0 / vp.height, w: (x1 - x0) / vp.width, h: (y1 - y0) / vp.height })
            pos = s.indexOf(q, pos + q.length)
        }
    }
    return out
}

function addUnique(e: Entry, rects: Rect[]) {
    let added = 0
    for (const r of rects) {
        const dup = e.rects.some(o => Math.abs(o.x - r.x) < 1e-3 && Math.abs(o.y - r.y) < 1e-3 && Math.abs(o.w - r.w) < 1e-3)
        if (!dup) { e.rects.push(r); added++ }
    }
    return added
}

async function findEverywhere() {
    const q = findText.value.trim()
    if (!q) { findStatus.value = 'Type the text you want to black out.'; return }
    if (!entries.value.length) { findStatus.value = 'Add a PDF first.'; return }
    findStatus.value = 'Searching…'
    let total = 0, pages = 0
    for (const e of entries.value) {
        const n = addUnique(e, await findRects(e, q, findCase.value))
        if (n) { total += n; pages++; composeThumb(e, false) }
    }
    findStatus.value = total
        ? `Blacked out ${total} match${total === 1 ? '' : 'es'} on ${pages} page${pages === 1 ? '' : 's'}. Check the pages before downloading.`
        : 'No matches. Scanned pages and images have no searchable text, so draw boxes on them by hand.'
    refresh()
}


/*
|--------------------------------------------------------------------------
| Page editor: draw and remove black boxes
|--------------------------------------------------------------------------
*/

const editor = ref<HTMLDialogElement | null>(null)
const edCanvas = ref<HTMLCanvasElement | null>(null)
const edStage = ref<HTMLElement | null>(null)
const ed = shallowReactive({ entry: null as Entry | null, disp: null as HTMLCanvasElement | null, sel: -1, msg: '' })
const edFindText = ref('')
const edIndex = computed(() => ed.entry ? entries.value.indexOf(ed.entry) : -1)
let draft: Rect | null = null
let start: Point | null = null

function openEditor(e: Entry) {
    ed.entry = e
    ed.sel = -1
    if (!editor.value!.open) editor.value!.showModal()
    loadEditor()
}

async function loadEditor() {
    const e = ed.entry, stage = edStage.value, canvas = edCanvas.value
    if (!e || !stage || !canvas) return
    ed.msg = e.kind === 'pdf'
        ? 'Drag on the page to draw a black box. Click a box to select it.'
        : 'Images have no searchable text. Drag on the page to draw a black box.'
    const [dw, dh] = dispSize(e)
    const maxW = Math.max(200, stage.clientWidth - 32), maxH = Math.max(240, window.innerHeight - 220)
    const fit = Math.min(maxW / dw, maxH / dh)
    const base = await renderBase(e, fit * (window.devicePixelRatio || 1))
    if (ed.entry !== e) return
    ed.disp = rotateCanvas(base, e.rot)
    canvas.width = ed.disp.width
    canvas.height = ed.disp.height
    canvas.style.width = `${dw * fit}px`
    canvas.style.height = `${dh * fit}px`
    paint()
}

function paint() {
    const canvas = edCanvas.value, e = ed.entry
    if (!ed.disp || !canvas || !e) return
    const ctx = canvas.getContext('2d')!, W = canvas.width, H = canvas.height
    ctx.drawImage(ed.disp, 0, 0)
    e.rects.forEach((r, i) => {
        const d = mapRect(r, e.rot, baseToDisp)
        ctx.fillStyle = '#000'
        ctx.fillRect(d.x * W, d.y * H, d.w * W, d.h * H)
        if (i === ed.sel) {
            ctx.save()
            ctx.strokeStyle = getComputedStyle(document.documentElement).getPropertyValue('--warn').trim() || '#d2ad62'
            ctx.lineWidth = 3
            ctx.setLineDash([8, 5])
            ctx.strokeRect(d.x * W - 2, d.y * H - 2, d.w * W + 4, d.h * H + 4)
            ctx.restore()
        }
    })
    if (draft) {
        ctx.fillStyle = 'rgba(0,0,0,.65)'
        ctx.fillRect(draft.x * W, draft.y * H, draft.w * W, draft.h * H)
    }
}

function pointerPos(ev: PointerEvent): Point {
    const r = edCanvas.value!.getBoundingClientRect()
    return [Math.min(1, Math.max(0, (ev.clientX - r.left) / r.width)), Math.min(1, Math.max(0, (ev.clientY - r.top) / r.height))]
}

function pointerDown(ev: PointerEvent) {
    const e = ed.entry
    if (!e) return
    const [u, v] = pointerPos(ev)
    let hit = -1
    e.rects.forEach((r, i) => {
        const d = mapRect(r, e.rot, baseToDisp)
        if (u >= d.x && u <= d.x + d.w && v >= d.y && v <= d.y + d.h) hit = i   // last one wins: it is drawn on top
    })
    if (hit >= 0) {
        ed.sel = hit
        paint()
        return
    }
    ed.sel = -1
    start = [u, v]
    draft = { x: u, y: v, w: 0, h: 0 }
    edCanvas.value!.setPointerCapture(ev.pointerId)
    paint()
}

function pointerMove(ev: PointerEvent) {
    if (!start) return
    const [u, v] = pointerPos(ev), [su, sv] = start
    draft = { x: Math.min(u, su), y: Math.min(v, sv), w: Math.abs(u - su), h: Math.abs(v - sv) }
    paint()
}

function pointerUp() {
    if (!start || !draft || !ed.entry) return
    const d = draft, r = edCanvas.value!.getBoundingClientRect()
    start = null
    draft = null
    if (d.w * r.width > 4 && d.h * r.height > 4) ed.entry.rects.push(mapRect(d, ed.entry.rot, dispToBase))
    paint()
}

function undoBox() {
    if (ed.entry?.rects.length) {
        ed.entry.rects.pop()
        ed.sel = -1
        paint()
    }
}

function deleteSelected() {
    if (ed.sel < 0 || !ed.entry) return
    ed.entry.rects.splice(ed.sel, 1)
    ed.sel = -1
    paint()
}

function clearPage() {
    if (!ed.entry) return
    ed.entry.rects = []
    ed.sel = -1
    paint()
}

function editorKey(ev: KeyboardEvent) {
    if ((ev.key === 'Delete' || ev.key === 'Backspace') && (ev.target as HTMLElement).tagName !== 'INPUT') {
        ev.preventDefault()
        deleteSelected()
    }
}

async function edFind() {
    const q = edFindText.value.trim()
    if (!q || !ed.entry) return
    const n = addUnique(ed.entry, await findRects(ed.entry, q, findCase.value))
    ed.msg = n ? `Blacked out ${n} match${n === 1 ? '' : 'es'}.` : 'No matches on this page.'
    paint()
}

function step(dir: number) {
    const next = entries.value[edIndex.value + dir]
    if (!next || !ed.entry) return
    composeThumb(ed.entry)
    ed.entry = next
    ed.sel = -1
    loadEditor()
}

function closeEditor() {
    if (ed.entry) composeThumb(ed.entry, false)
    ed.disp = null
    refresh()
}


/*
|--------------------------------------------------------------------------
| Download
|--------------------------------------------------------------------------
*/

async function exportPdf() {
    exportError.value = false
    if (wm.on && wm.text.trim()) {
        try {
            wmFont!.widthOfTextAtSize(wm.text, 12)
        } catch {
            exportStatus.value = 'The watermark can only use basic Latin letters, numbers and punctuation. Change the text and try again.'
            exportError.value = true
            return
        }
    }
    exporting.value = true
    try {
        const list = entries.value
        const out = await PDFDocument.create()
        const font = wm.on && wm.text.trim() ? await out.embedFont(StandardFonts.HelveticaBold) : null

        // Copy untouched PDF pages in one pass per source file so shared fonts aren't duplicated
        const plan = new Map<string, number[]>()
        for (const e of list) {
            if (e.kind === 'pdf' && !e.rects.length) plan.set(e.src, [...(plan.get(e.src) ?? []), e.index])
        }
        const copied = new Map<string, PDFPage[]>()
        for (const [sid, idxs] of plan) {
            const src = sources.get(sid) as PdfSource
            exportStatus.value = `Reading ${src.name}…`
            src.lib = src.lib || await PDFDocument.load(src.bytes, { ignoreEncryption: true })
            copied.set(sid, await out.copyPages(src.lib, idxs))
        }
        const used = new Map<string, number>(), imgCache = new Map<string, PDFImage>()

        for (const [i, e] of list.entries()) {
            const src = source(e)
            exportStatus.value = `Building page ${i + 1} of ${list.length}…`
            let page: PDFPage
            if (src.kind === 'pdf' && !e.rects.length) {
                const k = used.get(e.src) || 0
                used.set(e.src, k + 1)
                page = out.addPage(copied.get(e.src)![k]!)
                page.setRotation(degrees(norm(page.getRotation().angle + e.rot)))
            } else {
                let img: PDFImage | undefined
                if (src.kind === 'image' && !e.rects.length) {
                    img = imgCache.get(e.src)
                    if (!img) {
                        img = src.embedType === 'png' ? await out.embedPng(src.embedBytes) : await out.embedJpg(src.embedBytes)
                        imgCache.set(e.src, img)
                    }
                } else {
                    // Flatten: render to pixels, burn the black boxes in, and embed only the image
                    const c = await renderBase(e, src.kind === 'pdf' ? 2.5 : src.canvas.width / e.wPt)
                    burnRects(c, e.rects)
                    const type = src.kind === 'image' && src.embedType === 'png' ? 'png' : 'jpg'
                    const bytes = await canvasBytes(c, type)
                    img = type === 'png' ? await out.embedPng(bytes) : await out.embedJpg(bytes)
                }
                page = out.addPage([e.wPt, e.hPt])
                page.drawImage(img, { x: 0, y: 0, width: e.wPt, height: e.hPt })
                if (e.rot) page.setRotation(degrees(e.rot))
            }
            if (font) drawWmPdf(page, font)
        }

        exportStatus.value = 'Saving…'
        const bytes = await out.save()
        let name = outName.value.trim() || 'combined.pdf'
        if (!/\.pdf$/i.test(name)) name += '.pdf'
        const url = URL.createObjectURL(new Blob([bytes as Uint8Array<ArrayBuffer>], { type: 'application/pdf' }))
        const a = document.createElement('a')
        a.href = url
        a.download = name
        a.click()
        setTimeout(() => URL.revokeObjectURL(url), 10000)
        exportStatus.value = `Downloaded ${name} (${list.length} pages, ${(bytes.length / 1048576).toFixed(1)} MB).`
    } catch (err) {
        console.error(err)
        exportStatus.value = `Couldn't build the PDF: ${(err as Error)?.message || err}`
        exportError.value = true
    } finally {
        exporting.value = false
    }
}


/*
|--------------------------------------------------------------------------
| Sample document to try the tools
|--------------------------------------------------------------------------
*/

async function loadSample() {
    const d = await PDFDocument.create()
    const f = await d.embedFont(StandardFonts.Helvetica), fb = await d.embedFont(StandardFonts.HelveticaBold)
    const pages: [string, string[]][] = [
        ['Residential Lease Agreement', ['Sample document for trying the tools', '', 'Tenant: Jordan Avery', 'Unit 4B, 218 Larch Street, Portland OR 97209',
            'Lease term: 12 months starting March 1, 2027', 'Monthly rent: $1,850.00 due on the 1st', 'Security deposit: $1,850.00',
            'Bank account number: 4417-2290-1185', 'Routing: 000000000 (sample)']],
        ['Section 2: Utilities and Parking', ['Tenant pays electricity and internet.', 'Landlord pays water, sewer and trash.',
            'One assigned parking space: P-17.', 'Contact Jordan Avery at the unit for access.']],
        ['Signatures', ['Tenant: Jordan Avery  ____________________', 'Landlord: Larch Street Holdings  ____________________', 'Date: ____________']],
    ]
    for (const [title, lines] of pages) {
        const p = d.addPage([612, 792])
        p.drawText(title, { x: 72, y: 700, size: 22, font: fb })
        lines.forEach((l, i) => p.drawText(l, { x: 72, y: 660 - i * 22, size: 12, font: f, color: rgb(.15, .15, .2) }))
    }
    await addPdf(await d.save(), 'sample-lease.pdf')
    findText.value = 'Jordan Avery'
}
</script>

<template>
    <main>
        <div class="page">

            <div class="page-head">
                <div>
                    <h1>PDF Workbench</h1>
                    <p class="desc">
                        Combine PDFs and images, reorder and rotate pages, add a watermark and black out text.
                        Your files stay in this browser and are never uploaded.
                    </p>
                </div>
                <div class="actions">
                    <input v-model="outName" type="text" class="file-name" aria-label="File name">
                    <button class="primary" :disabled="!entries.length || exporting" @click="exportPdf">Download PDF</button>
                </div>
            </div>
            <p v-if="exportStatus" class="status" :class="{ 'err-text': exportError }">{{ exportStatus }}</p>

            <div class="layout">

                <!-- Settings -->

                <aside class="side">
                    <section class="panel">
                        <h3>Add files</h3>
                        <label class="drop" :class="{ over }">
                            <span>Drop PDFs or images here</span>
                            <span class="hint">or click to choose. JPG, PNG, WebP, GIF, BMP</span>
                            <input type="file" accept="application/pdf,.pdf,image/*" multiple hidden @change="pickFiles">
                        </label>
                        <p v-if="loadStatus" class="status" :class="{ 'err-text': loadError }">{{ loadStatus }}</p>
                    </section>

                    <section class="panel">
                        <h3>Watermark</h3>
                        <label class="check"><input v-model="wm.on" type="checkbox" class="switch"> Add to every page</label>
                        <label class="field">
                            <span class="label">Text</span>
                            <input v-model="wm.text" type="text">
                        </label>
                        <div class="field">
                            <span class="label">Position</span>
                            <div class="segmented">
                                <button v-for="l in layouts" :key="l.value" type="button" :class="{ active: wm.layout === l.value }" @click="wm.layout = l.value">{{ l.label }}</button>
                            </div>
                        </div>
                        <label class="field color">
                            <span class="label">Color</span>
                            <input v-model="wm.color" type="color">
                        </label>
                        <label class="field">
                            <span class="label">Size <span class="value">{{ wm.size }} pt</span></span>
                            <input v-model.number="wm.size" type="range" min="10" max="140">
                        </label>
                        <label class="field">
                            <span class="label">Opacity <span class="value">{{ wm.opacity }}%</span></span>
                            <input v-model.number="wm.opacity" type="range" min="5" max="100">
                        </label>
                        <label class="field">
                            <span class="label">Angle <span class="value">{{ wm.angle }}°</span></span>
                            <input v-model.number="wm.angle" type="range" min="-90" max="90">
                        </label>
                    </section>

                    <section class="panel">
                        <h3>Black out text</h3>
                        <label class="field">
                            <span class="label">Find on all pages</span>
                            <input v-model="findText" type="text" placeholder="e.g. account number, a name" @keydown.enter="findEverywhere">
                        </label>
                        <label class="check"><input v-model="findCase" type="checkbox"> Match case</label>
                        <button type="button" class="find" @click="findEverywhere">Black out matches</button>
                        <p v-if="findStatus" class="status">{{ findStatus }}</p>
                        <p class="hint">
                            Or click a page to draw black boxes by hand. Pages with black boxes become an image when you
                            download, so the hidden text is removed from the file, not just covered.
                        </p>
                    </section>
                </aside>


                <!-- Pages -->

                <section>
                    <div class="pages-head">
                        <span class="muted">{{ pageCount }} · Drag pages to reorder. Click a page to black out parts of it.</span>
                        <button v-if="entries.length" type="button" class="danger" @click="clearAll">
                            {{ clearArmed ? 'Click again to remove all' : 'Remove all' }}
                        </button>
                    </div>

                    <div v-if="!entries.length" class="empty">
                        <p class="empty-title">No pages yet</p>
                        <p>
                            Add PDFs and images on the left. Each image becomes a page, and every PDF page shows up here
                            so you can reorder, rotate, watermark and black out before downloading one combined PDF.
                        </p>
                        <button type="button" @click="loadSample">Load a sample document</button>
                    </div>

                    <div v-else class="grid">
                        <div
                            v-for="(e, i) in entries"
                            :key="e.id"
                            class="card"
                            :class="{ dragging: dragId === e.id, 'drop-before': dropMark?.id === e.id && !dropMark.after, 'drop-after': dropMark?.id === e.id && dropMark.after }"
                            draggable="true"
                            @dragstart="cardDragStart($event, e)"
                            @dragover="cardDragOver($event, e)"
                            @drop="cardDrop"
                            @dragend="cardDragEnd"
                        >
                            <span v-if="e.rects.length" class="badge blacked">{{ e.rects.length }} blacked out</span>
                            <button type="button" class="thumb" :aria-label="`Black out parts of page ${i + 1}`" @click="openEditor(e)">
                                <span v-if="e.thumb" :ref="el => placeCanvas(el, e.thumb)" class="canvas"></span>
                                <span v-else class="spinner"></span>
                            </button>
                            <div class="meta">
                                <span class="num">{{ i + 1 }}</span>
                                <span class="src" :title="label(e)">{{ label(e) }}</span>
                            </div>
                            <div class="tools">
                                <button v-for="t in tools" :key="t.act" type="button" class="icon" :class="t.act" :aria-label="t.label" :title="t.label" @click="act(t.act, e)">
                                    <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" v-html="t.svg"></svg>
                                </button>
                            </div>
                        </div>
                    </div>
                </section>

            </div>
        </div>


        <!-- Page editor -->

        <dialog ref="editor" class="editor" @close="closeEditor" @keydown="editorKey">
            <form method="dialog">
                <div class="ed-head">
                    <strong>Page {{ edIndex + 1 }} of {{ entries.length }}</strong>
                    <button type="button" aria-label="Previous page" :disabled="edIndex <= 0" @click="step(-1)">&larr;</button>
                    <button type="button" aria-label="Next page" :disabled="edIndex >= entries.length - 1" @click="step(1)">&rarr;</button>
                    <button type="button" @click="undoBox">Undo</button>
                    <button type="button" :disabled="ed.sel < 0" @click="deleteSelected">Delete box</button>
                    <button type="button" class="danger" @click="clearPage">Clear page</button>
                    <button class="primary" value="done">Done</button>
                </div>
                <div class="ed-find">
                    <div class="input-row">
                        <input v-model="edFindText" type="text" placeholder="Find text on this page" :disabled="ed.entry?.kind !== 'pdf'" @keydown.enter.prevent="edFind">
                        <button type="button" :disabled="ed.entry?.kind !== 'pdf'" @click="edFind">Black out matches</button>
                    </div>
                    <p class="hint">{{ ed.msg }}</p>
                </div>
                <div ref="edStage" class="ed-stage">
                    <canvas ref="edCanvas" @pointerdown="pointerDown" @pointermove="pointerMove" @pointerup="pointerUp"></canvas>
                </div>
            </form>
        </dialog>
    </main>
</template>

<style scoped>
.page {
    max-width: 1280px;
}

.page-head {
    position: sticky;
    top: -48px;
    z-index: 5;
    margin: -48px 0 16px;
    padding: 48px 0 16px;
    background-color: var(--bg);
    border-bottom: 1px solid var(--line);
}

.file-name {
    width: 220px;
}

.status {
    margin-top: 8px;
    font-size: var(--fs-sm);
    color: var(--muted);
}


/*
|--------------------------------------------------------------------------
| Layout: settings on the left, pages on the right
|--------------------------------------------------------------------------
*/

.layout {
    display: grid;
    grid-template-columns: 300px minmax(0, 1fr);
    gap: 20px;
    align-items: start;
    margin-top: 16px;
}

.side {
    display: grid;
    gap: 12px;
}

.side .panel {
    display: grid;
    gap: 12px;
    margin: 0;
}

.side h3 {
    margin: 0;
}

.label .value {
    float: right;
    color: var(--text-2);
}

.field.color input {
    width: 100%;
}

.find {
    justify-self: start;
}



/*
|--------------------------------------------------------------------------
| Page grid
|--------------------------------------------------------------------------
*/

.pages-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    min-height: var(--control-h);
    margin-bottom: 12px;
    font-size: var(--fs-sm);
}

/* Four position buttons on one line in the 300px column */
.segmented button {
    padding: 0 8px;
}

.empty-title {
    font-size: var(--fs-lg);
    color: var(--text);
}

.empty p {
    max-width: 52ch;
}

.grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(176px, 1fr));
    gap: 14px;
}

.card {
    position: relative;
    display: grid;
    background-color: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    user-select: none;
}

.card.dragging {
    opacity: 0.4;
}

.card.drop-before::before,
.card.drop-after::after {
    content: "";
    position: absolute;
    top: 6px;
    bottom: 6px;
    width: 2px;
    background-color: var(--text);
    border-radius: 1px;
}

.card.drop-before::before {
    left: -9px;
}

.card.drop-after::after {
    right: -9px;
}

.thumb {
    display: grid;
    place-items: center;
    width: 100%;
    height: 200px;
    padding: 10px;
    background-color: var(--sunken);
    border: none;
    border-radius: var(--radius-lg) var(--radius-lg) 0 0;
    cursor: zoom-in;
}

.thumb:hover {
    background-color: var(--sunken);
}

.thumb :deep(canvas) {
    display: block;
    max-width: 100%;
    max-height: 180px;
    background-color: #ffffff;
    box-shadow: 0 1px 3px rgba(0, 0, 0, 0.5);
}

.badge.blacked {
    position: absolute;
    z-index: 1;
    top: 8px;
    left: 8px;
    color: var(--text);
    background-color: var(--bg);
}

.meta {
    display: flex;
    align-items: baseline;
    gap: 8px;
    min-width: 0;
    padding: 8px 10px 0;
}

.num {
    padding: 0 6px;
    font-size: var(--fs-xs);
    color: var(--text);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius);
}

.src {
    min-width: 0;
    overflow: hidden;
    font-size: var(--fs-xs);
    white-space: nowrap;
    text-overflow: ellipsis;
    color: var(--muted);
}

.tools {
    display: flex;
    justify-content: space-between;
    padding: 6px 6px 8px;
}

.tools button {
    width: 28px;
    height: 28px;
    color: var(--muted);
    border-color: transparent;
}

.tools button:hover {
    color: var(--text);
}

.tools button.del:hover {
    color: var(--err);
}


/*
|--------------------------------------------------------------------------
| Page editor
|--------------------------------------------------------------------------
*/

.editor {
    width: min(1000px, calc(100vw - 24px));
    padding: 0;
}

.editor form {
    display: grid;
    grid-template-rows: auto auto minmax(0, 1fr);
    max-height: calc(100vh - 26px);
}

.ed-head,
.ed-find {
    padding: 10px 14px;
    border-bottom: 1px solid var(--border);
}

.ed-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
}

.ed-head strong {
    margin-right: auto;
    font-weight: 500;
}

.ed-find {
    display: grid;
    gap: 6px;
}

.ed-stage {
    display: grid;
    place-items: center;
    min-height: 300px;
    padding: 16px;
    overflow: auto;
    background-color: var(--sunken);
}

.ed-stage canvas {
    background-color: #ffffff;
    box-shadow: 0 2px 8px rgba(0, 0, 0, 0.5);
    cursor: crosshair;
    touch-action: none;
}


/*
|--------------------------------------------------------------------------
| Small screens
|--------------------------------------------------------------------------
*/

@media only screen and (max-width: 1050px) {
    .page-head {
        top: -23px;
        margin-top: -72px;
        padding-top: 72px;
    }
}

@media only screen and (max-width: 760px) {
    .layout {
        grid-template-columns: minmax(0, 1fr);
    }

    .page-head {
        position: static;
        margin-top: 0;
        padding-top: 0;
    }

    .file-name {
        width: 100%;
    }
}
</style>
