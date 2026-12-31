<script setup lang="ts">
import { computed, ref } from "vue"
import JSZip from "jszip"

function setPageTitle(title: string) {

    document.title = `${title} | Ignore Me Tools`
}
setPageTitle('SVG to Favicon')

const svgFile = ref<File | null>(null)
const svgUrl = ref<string>("")

const faviconSizes = [
    16,
    32,
    48,
    64,
    96,
    128,
    256,
]

const selectedSizes = ref<number[]>([
    16,
    32,
    48,
])

const appleTouchIcon = ref(true)

const canDownload = computed(() => {
    return svgFile.value !== null &&
        (
            selectedSizes.value.length > 0 ||
            appleTouchIcon.value
        )
})

function selectSVG(event: Event) {
    const input = event.target as HTMLInputElement
    const file = input.files?.[0]

    if (!file) return

    if (
        file.type !== "image/svg+xml" &&
        !file.name.toLowerCase().endsWith(".svg")
    ) {
        alert("Please select an SVG file.")
        input.value = ""
        return
    }

    if (svgUrl.value) {
        URL.revokeObjectURL(svgUrl.value)
    }

    svgFile.value = file
    svgUrl.value = URL.createObjectURL(file)
}

async function svgToPng(
    file: File,
    size: number
): Promise<Blob> {

    const url = URL.createObjectURL(file)

    try {
        const img = await new Promise<HTMLImageElement>(
            (resolve, reject) => {
                const image = new Image()

                image.onload = () => resolve(image)
                image.onerror = () => reject(
                    new Error("Could not load SVG")
                )

                image.src = url
            }
        )

        const canvas = document.createElement("canvas")

        canvas.width = size
        canvas.height = size

        const ctx = canvas.getContext("2d")

        if (!ctx) {
            throw new Error("Canvas is not supported")
        }

        ctx.clearRect(
            0,
            0,
            size,
            size
        )

        ctx.drawImage(
            img,
            0,
            0,
            size,
            size
        )

        return await new Promise<Blob>(
            (resolve, reject) => {

                canvas.toBlob(
                    blob => {
                        if (!blob) {
                            reject(
                                new Error("Could not create PNG")
                            )
                            return
                        }

                        resolve(blob)
                    },
                    "image/png"
                )
            }
        )
    } finally {
        URL.revokeObjectURL(url)
    }
}

async function downloadZip() {
    if (!svgFile.value) return

    const zip = new JSZip()

    /*
     * Original SVG
     */
    zip.file(
        "icon.svg",
        svgFile.value
    )

    /*
     * Selected favicon sizes
     */
    for (const size of selectedSizes.value) {

        const png = await svgToPng(
            svgFile.value,
            size
        )

        zip.file(
            `favicon-${size}x${size}.png`,
            png
        )
    }

    /*
     * Apple Touch Icon
     */
    if (appleTouchIcon.value) {

        const appleIcon = await svgToPng(
            svgFile.value,
            180
        )

        zip.file(
            "apple-touch-icon.png",
            appleIcon
        )
    }

    /*
     * Generate ZIP
     */
    const blob = await zip.generateAsync({
        type: "blob"
    })

    const url = URL.createObjectURL(blob)

    const a = document.createElement("a")

    a.href = url
    a.download = "icons.zip"

    a.click()

    URL.revokeObjectURL(url)
}
</script>

<template>
    <main>
        <div class="page">
            <div class="page-head">
                <div>
                    <h1>SVG to Favicon</h1>
                    <p class="desc">Turns an SVG into favicon PNGs and an Apple Touch Icon, packed in one ZIP. The file stays in your browser.</p>
                </div>
                <div class="actions">
                    <button class="primary" :disabled="!canDownload" @click="downloadZip">Download ZIP</button>
                </div>
            </div>

            <!-- Upload -->

            <label class="drop">
                <span>{{ svgFile ? svgFile.name : 'Select SVG' }}</span>
                <span class="hint">{{ svgFile ? 'Click to choose another file' : 'Click to choose an .svg file' }}</span>
                <input type="file" accept=".svg,image/svg+xml" hidden @change="selectSVG">
            </label>

            <!-- Preview and options -->

            <div v-if="svgFile" class="setup">
                <div class="preview">
                    <img :src="svgUrl" alt="SVG Preview">
                </div>

                <section>
                    <h3>Favicon sizes</h3>
                    <div class="sizes">
                        <label v-for="size in faviconSizes" :key="size" class="check">
                            <input v-model="selectedSizes" type="checkbox" :value="size">
                            {{ size }}×{{ size }}
                        </label>
                    </div>

                    <h3>Other icons</h3>
                    <label class="check">
                        <input v-model="appleTouchIcon" type="checkbox">
                        Apple Touch Icon (180×180)
                    </label>
                </section>
            </div>
        </div>
    </main>
</template>

<style scoped>
.page {
    max-width: 720px;
}


.setup {
    display: grid;
    grid-template-columns: 160px minmax(0, 1fr);
    gap: 24px;
    align-items: start;
    margin-top: 24px;
}

.preview {
    width: 160px;
    height: 160px;
    padding: 16px;
    background-color: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
}

.preview img {
    display: block;
    width: 100%;
    height: 100%;
    object-fit: contain;
}

h3 {
    margin: 0 0 10px;
}

.sizes + h3 {
    margin-top: 20px;
}

.sizes {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(110px, 1fr));
    gap: 10px;
}

@media only screen and (max-width: 710px) {
    .setup {
        grid-template-columns: minmax(0, 1fr);
    }
}
</style>
