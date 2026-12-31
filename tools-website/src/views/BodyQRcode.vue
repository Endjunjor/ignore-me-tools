<script setup lang="ts">
import { ref, watch, onMounted } from 'vue'
import QRCodeStyling, {
    DotType,
    CornerSquareType,
    CornerDotType
} from 'qr-code-styling'

function setPageTitle(title: string) {

    document.title = `${title} | Ignore Me Tools`

}
setPageTitle('QR Code Generator')

const defaultValue = 'https://tools.ign-me.com'

const qrValue = ref(defaultValue)

const qrColor = ref('#000000')
const backgroundColor = ref('#ffffff')
const transparentBackground = ref(false)

const logo = ref<string | undefined>(undefined)

const qrContainer = ref<HTMLElement | null>(null)

type QRDesign =
    | 'square'
    | 'rounded'
    | 'dots'
    | 'classy'
    | 'extra-rounded'

const design = ref<QRDesign>('square')

const qr = new QRCodeStyling({
    width: 400,
    height: 400,

    type: 'svg',

    data: defaultValue,

    margin: 16,

    qrOptions: {
        errorCorrectionLevel: 'H'
    },

    dotsOptions: {
        color: '#000000',
        type: 'square'
    },

    backgroundOptions: {
        color: '#ffffff'
    },

    imageOptions: {
        imageSize: 0.3,
        hideBackgroundDots: true,
        margin: 5,
        saveAsBlob: true,
        crossOrigin: 'anonymous'
    }
})


/*
|--------------------------------------------------------------------------
| QR Designs
|--------------------------------------------------------------------------
*/

function getDesignOptions() {
    switch (design.value) {

        case 'rounded':
            return {
                dotsOptions: {
                    type: 'rounded' as DotType
                },
                cornersSquareOptions: {
                    type: 'extra-rounded' as CornerSquareType
                },
                cornersDotOptions: {
                    type: 'dot' as CornerDotType
                }
            }

        case 'dots':
            return {
                dotsOptions: {
                    type: 'dots' as DotType
                },
                cornersSquareOptions: {
                    type: 'dot' as CornerSquareType
                },
                cornersDotOptions: {
                    type: 'dot' as CornerDotType
                }
            }

        case 'classy':
            return {
                dotsOptions: {
                    type: 'classy' as DotType
                },
                cornersSquareOptions: {
                    type: 'square' as CornerSquareType
                },
                cornersDotOptions: {
                    type: 'square' as CornerDotType
                }
            }

        case 'extra-rounded':
            return {
                dotsOptions: {
                    type: 'extra-rounded' as DotType
                },
                cornersSquareOptions: {
                    type: 'extra-rounded' as CornerSquareType
                },
                cornersDotOptions: {
                    type: 'dot' as CornerDotType
                }
            }

        default:
            return {
                dotsOptions: {
                    type: 'square' as DotType
                },
                cornersSquareOptions: {
                    type: 'square' as CornerSquareType
                },
                cornersDotOptions: {
                    type: 'square' as CornerDotType
                }
            }
    }
}


/*
|--------------------------------------------------------------------------
| Update QR
|--------------------------------------------------------------------------
*/

function updateQR() {
    const style = getDesignOptions()

    qr.update({
        data: qrValue.value || defaultValue,

        // Local image gets placed inside QR
        image: logo.value,

        dotsOptions: {
            color: qrColor.value,
            ...style.dotsOptions
        },

        backgroundOptions: {
            color: transparentBackground.value
                ? 'transparent'
                : backgroundColor.value
        },

        cornersSquareOptions: {
            color: qrColor.value,
            ...style.cornersSquareOptions
        },

        cornersDotOptions: {
            color: qrColor.value,
            ...style.cornersDotOptions
        },

        imageOptions: {
            // Logo can use up to ~30% of QR
            imageSize: 0.3,

            // Remove QR dots underneath the image
            hideBackgroundDots: true,

            // Space between image and QR
            margin: 5,

            // IMPORTANT:
            // Embed image data into generated SVG
            saveAsBlob: true
        }
    })
}


/*
|--------------------------------------------------------------------------
| QR content
|--------------------------------------------------------------------------
*/

function resetQR() {
    qrValue.value = defaultValue
}


/*
|--------------------------------------------------------------------------
| Colors
|--------------------------------------------------------------------------
*/

function resetColors() {
    qrColor.value = '#000000'
    backgroundColor.value = '#ffffff'
    transparentBackground.value = false
}


/*
|--------------------------------------------------------------------------
| Local Logo
|--------------------------------------------------------------------------
*/

function selectLogo(event: Event) {
    const input = event.target as HTMLInputElement
    const file = input.files?.[0]

    if (!file) {
        return
    }

    const allowedTypes = [
        'image/png',
        'image/jpeg',
        'image/webp',
        'image/svg+xml'
    ]

    if (!allowedTypes.includes(file.type)) {
        input.value = ''
        return
    }

    const reader = new FileReader()

    reader.onload = () => {
        if (typeof reader.result !== 'string') {
            return
        }

        logo.value = reader.result
        updateQR()
    }

    reader.readAsDataURL(file)
}

function removeLogo() {
    logo.value = undefined

    qr.update({
        image: undefined
    })

    updateQR()
}


/*
|--------------------------------------------------------------------------
| Export SVG
|--------------------------------------------------------------------------
*/

async function exportSVG() {
    await qr.download({
        name: 'qr-code',
        extension: 'svg'
    })
}

/*
|--------------------------------------------------------------------------
| Export PNG / JPG
|--------------------------------------------------------------------------
*/

async function exportRaster(
    format: 'png' | 'jpeg',
    size: 128 | 256 | 512
) {
    /*
     * JPEG cannot have transparency.
     * Temporarily change the background to white.
     */
    const needsWhiteBackground =
        format === 'jpeg' &&
        transparentBackground.value

    if (needsWhiteBackground) {
        qr.update({
            backgroundOptions: {
                color: '#ffffff'
            }
        })
    }

    qr.update({
        width: size,
        height: size
    })

    try {
        await qr.download({
            name: `qr-code-${size}`,
            extension: format
        })
    }
    finally {
        /*
         * Restore preview size and current settings
         */
        qr.update({
            width: 400,
            height: 400
        })

        updateQR()
    }
}


/*
|--------------------------------------------------------------------------
| Mount
|--------------------------------------------------------------------------
*/

onMounted(() => {
    if (qrContainer.value) {
        qr.append(qrContainer.value)
    }
})


/*
|--------------------------------------------------------------------------
| Watch Settings
|--------------------------------------------------------------------------
*/

watch(
    [
        qrValue,
        qrColor,
        backgroundColor,
        transparentBackground,
        design,
        logo
    ],
    updateQR
)
</script>

<template>
    <main>
        <div class="page">
            <div class="page-head">
                <div>
                    <h1>QR Code Generator</h1>
                    <p class="desc">QR codes are made in your browser. A center image stays on your device and is not uploaded.</p>
                </div>
            </div>

            <div class="qr-layout">

                <!-- QR Preview -->

                <div
                    ref="qrContainer"
                    class="qr-preview"
                    :class="{
                        'transparent-preview': transparentBackground
                    }"
                ></div>


                <!-- Controls -->

                <div class="qr-controls">

                    <!-- Content -->

                    <div class="control-section">

                        <h3>Content</h3>

                        <label>
                            QR content
                        </label>

                        <input
                            v-model="qrValue"
                            type="text"
                            placeholder="URL or custom text"
                        >

                        <button @click="resetQR">
                            Reset
                        </button>

                    </div>


                    <!-- Design -->

                    <div class="design-section">

                        <h3>Design</h3>

                        <div class="design-grid segmented">

                            <button
                                :class="{ active: design === 'square' }"
                                @click="design = 'square'"
                            >
                                Square
                            </button>

                            <button
                                :class="{ active: design === 'rounded' }"
                                @click="design = 'rounded'"
                            >
                                Rounded
                            </button>

                            <button
                                :class="{ active: design === 'dots' }"
                                @click="design = 'dots'"
                            >
                                Dots
                            </button>

                            <button
                                :class="{ active: design === 'classy' }"
                                @click="design = 'classy'"
                            >
                                Classy
                            </button>

                            <button
                                :class="{ active: design === 'extra-rounded' }"
                                @click="design = 'extra-rounded'"
                            >
                                Extra rounded
                            </button>

                        </div>

                    </div>


                    <!-- Logo -->

                    <div class="logo-section">

                        <h3>Center image</h3>

                        <input
                            type="file"
                            accept="image/png,image/jpeg,image/webp,image/svg+xml"
                            @change="selectLogo"
                        >

                        <div
                            v-if="logo"
                            class="logo-preview"
                        >

                            <img
                                :src="logo"
                                alt="QR logo preview"
                            >

                            <button @click="removeLogo">
                                Remove image
                            </button>

                        </div>

                        <p class="local-info">
                            Your image stays on your device and is not uploaded.
                        </p>

                    </div>


                    <!-- Colors -->

                    <div class="color-section">

                        <h3>Colors</h3>


                        <!-- QR color -->

                        <div class="color-control">

                            <label>
                                QR color
                            </label>

                            <div class="color-input">

                                <input
                                    v-model="qrColor"
                                    type="color"
                                >

                                <input
                                    v-model="qrColor"
                                    type="text"
                                >

                            </div>

                        </div>


                        <!-- Background Color -->

                        <div class="color-control">

                            <label>
                                Background
                            </label>

                            <div class="color-input">

                                <input
                                    v-model="backgroundColor"
                                    type="color"
                                    :disabled="transparentBackground"
                                >

                                <input
                                    v-model="backgroundColor"
                                    type="text"
                                    :disabled="transparentBackground"
                                >

                            </div>


                            <!-- Transparent -->

                            <label class="transparent-option">

                                <input
                                    v-model="transparentBackground"
                                    type="checkbox"
                                >

                                Transparent background

                            </label>

                        </div>


                        <button @click="resetColors">
                            Reset colors
                        </button>

                    </div>


                    <!-- Export -->

                    <div class="export-section">

                        <h3>Export</h3>


                        <!-- SVG -->

                        <div class="export-group">

                            <label>
                                SVG
                            </label>

                            <button @click="exportSVG">
                                Export SVG
                            </button>

                        </div>


                        <!-- PNG -->

                        <div class="export-group">

                            <label>
                                PNG
                            </label>

                            <div class="export-buttons">

                                <button @click="exportRaster('png', 128)">
                                    128px
                                </button>

                                <button @click="exportRaster('png', 256)">
                                    256px
                                </button>

                                <button @click="exportRaster('png', 512)">
                                    512px
                                </button>

                            </div>

                        </div>


                        <!-- JPG -->

                        <div class="export-group">

                            <label>
                                JPG
                            </label>

                            <div class="export-buttons">

                                <button @click="exportRaster('jpeg', 128)">
                                    128px
                                </button>

                                <button @click="exportRaster('jpeg', 256)">
                                    256px
                                </button>

                                <button @click="exportRaster('jpeg', 512)">
                                    512px
                                </button>

                            </div>

                            <small v-if="transparentBackground">
                                JPG does not support transparency.
                                A white background will be used.
                            </small>

                        </div>

                    </div>

                </div>
            </div>
        </div>
    </main>
</template>

<style scoped>
/*
|--------------------------------------------------------------------------
| Layout: settings on the left, the preview stays in view on the right
|--------------------------------------------------------------------------
*/

.qr-layout {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 320px;
    gap: 32px;
    align-items: start;
}

.qr-preview {
    position: sticky;
    top: 0;
    grid-column: 2;
    grid-row: 1;

    width: 320px;
    height: 320px;
    padding: 16px;
    overflow: hidden;

    background-color: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
}

.qr-preview :deep(svg),
.qr-preview :deep(canvas) {
    display: block;
    width: 100%;
    height: 100%;
}

.qr-preview.transparent-preview {
    background-image:
        linear-gradient(45deg, var(--hover) 25%, transparent 25%),
        linear-gradient(-45deg, var(--hover) 25%, transparent 25%),
        linear-gradient(45deg, transparent 75%, var(--hover) 75%),
        linear-gradient(-45deg, transparent 75%, var(--hover) 75%);
    background-size: 20px 20px;
    background-position: 0 0, 0 10px, 10px -10px, -10px 0;
}

.qr-controls {
    grid-column: 1;
    grid-row: 1;
}


/*
|--------------------------------------------------------------------------
| Sections
|--------------------------------------------------------------------------
*/

.control-section,
.design-section,
.logo-section,
.color-section,
.export-section {
    display: grid;
    gap: 10px;
    padding: 20px 0;
    border-bottom: 1px solid var(--line);
}

.control-section {
    padding-top: 0;
}

.qr-controls h3 {
    margin: 0 0 4px;
}

.qr-controls label {
    font-size: var(--fs-xs);
    color: var(--muted);
}

.control-section > button,
.color-section > button {
    justify-self: start;
}

.logo-preview {
    display: flex;
    align-items: center;
    gap: 12px;
}

.logo-preview img {
    width: 48px;
    height: 48px;
    object-fit: contain;
    background-color: #ffffff;
    border-radius: var(--radius);
}

.local-info {
    font-size: var(--fs-xs);
    color: var(--muted);
}


/*
|--------------------------------------------------------------------------
| Colors
|--------------------------------------------------------------------------
*/

.color-control {
    display: grid;
    grid-template-columns: 160px minmax(0, 1fr);
    gap: 12px;
    align-items: center;
}

.color-input {
    display: flex;
    gap: 8px;
}

.color-input input[type="text"] {
    flex: 1;
}

.qr-controls .transparent-option {
    grid-column: 2;
    display: inline-flex;
    align-items: center;
    gap: 8px;
    width: fit-content;
    font-size: var(--fs);
    color: var(--text);
    cursor: pointer;
}


/*
|--------------------------------------------------------------------------
| Export
|--------------------------------------------------------------------------
*/

.export-section {
    gap: 0;
    border-bottom: none;
}

.export-group {
    display: grid;
    grid-template-columns: 160px minmax(0, 1fr);
    gap: 12px;
    align-items: center;
    padding: 8px 0;
}

.export-group + .export-group {
    border-top: 1px solid var(--line);
}

.export-group > button {
    justify-self: start;
}

.export-buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
}

.export-group small {
    grid-column: 2;
    font-size: var(--fs-xs);
    color: var(--muted);
}


/*
|--------------------------------------------------------------------------
| Small screens: preview on top
|--------------------------------------------------------------------------
*/

@media only screen and (max-width: 1150px) {
    .qr-layout {
        grid-template-columns: minmax(0, 1fr);
    }

    .qr-preview {
        position: static;
        grid-column: 1;
        grid-row: auto;
        width: 256px;
        height: 256px;
    }

    .qr-controls {
        grid-row: auto;
    }
}

@media only screen and (max-width: 710px) {
    .color-control,
    .export-group {
        grid-template-columns: minmax(0, 1fr);
    }

    .qr-controls .transparent-option,
    .export-group small {
        grid-column: 1;
    }
}
</style>
