<script setup lang="ts">
import { ref, computed, watch, onMounted } from "vue"
import wordsRaw from "@/assets/words.txt?raw";
import argon2 from "argon2-browser/dist/argon2-bundled.min.js"
import bcrypt from "bcryptjs"

import {
  md4,
  md5,
  sha1,
  sha224,
  sha256,
  sha384,
  sha512,
  sha3,
  blake2b,
  blake2s,
  blake3,
  pbkdf2,
  scrypt,
  createSHA256,
  createSHA512,
} from "hash-wasm"

function setPageTitle(title: string) {

    document.title = `${title} | Ignore Me Tools`

}
setPageTitle('Password Generator')

const uppercase = ref(true)
const lowercase = ref(true)
const numbers = ref(true)
const symbols = ref(true)

const firstUpper = ref(true)


const password = ref("")

const active_btn = ref(1)

const length_MIN = 8
const length_MAX = 128

const block = ref(4)
const lngBlock = ref(4)

const words = ref(4)

const lengthSlider = ref(40) // 0-100

function lengthSliderToValue(slider: number, MIN: number, MAX: number): number {
  const t = slider / 100

  return Math.round(MIN * Math.pow(MAX / MIN, t))
}

function lengthToSlider(length: number, MIN: number, MAX: number): number {
  length = Math.max(MIN, Math.min(MAX, length))

  return (
    Math.log(length / MIN) /
    Math.log(MAX / MIN)
  ) * 100
}

const length = computed({
  get() {
    return lengthSliderToValue(lengthSlider.value, length_MIN, length_MAX)
  },
  set(v: number) {
    lengthSlider.value = lengthToSlider(v, length_MIN, length_MAX)
  }
})

onMounted(() => {
  randomGenerator()
})

function randomGenerator(): string {
    const charset_lowercase = "abcdefghijklmnopqrstuvwxyz"
    const charset_uppercase = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
    const charset_numbers = "0123456789"
    const charset_symbols = "!@#$%^&*()_+~`|}{[]:;?><,./-="
    let charset = ""
    if (lowercase.value) charset += charset_lowercase
    if (uppercase.value) charset += charset_uppercase
    if (numbers.value) charset += charset_numbers
    if (symbols.value) charset += charset_symbols

    if (charset.length === 0) {
        password.value = ""
        return password.value
    }

    password.value = ""
    for (let i = 0; i < length.value; i++) {
        const randomIndex = Math.floor(Math.random() * charset.length)
        password.value += charset[randomIndex]
    }
    return password.value
}

function easyGenerator(): string {
    const charset_lowercase = "abcdefghijklmnopqrstuvwxyz"
    const charset_uppercase = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
    const charset_numbers = "0123456789"
    let charset = ""
    if (lowercase.value) charset += charset_lowercase
    if (uppercase.value) charset += charset_uppercase
    if (numbers.value) charset += charset_numbers
    if (charset.length === 0) {
        password.value = ""
        return password.value
    }
    password.value = ""
    for (let i = 0; i < block.value; i++) {
        for (let j = 0; j < lngBlock.value; j++) {
            const randomIndex = Math.floor(Math.random() * charset.length)
            password.value += charset[randomIndex]
        }
        if (i < block.value - 1){
            password.value += "-"
        }
    }
    return password.value
}

const wordList = wordsRaw
  .split(/\r?\n/)
  .map(w => w.trim())
  .filter(Boolean);

const selWord = ref("")

function wordsGenerator(): string {
    password.value = ""
    for (let i = 0; i < words.value; i++) {
        if (Math.floor(Math.random() * 2) === 1 && numbers.value === true) {
            const charset_numbers = "0123456789"
            for (let j = 0; j < 4; j++) {
                const randomIndex = Math.floor(Math.random() * charset_numbers.length)
                password.value += charset_numbers[randomIndex]
            }
        } else {
            
            const randomIndex = Math.floor(Math.random() * wordList.length)
            selWord.value = wordList[randomIndex] ?? "word"
            if (firstUpper.value) {
                selWord.value = selWord.value.charAt(0).toUpperCase() + selWord.value.slice(1)
            }
            password.value += selWord.value
        }
        if (i < words.value - 1){
            password.value += "-"
        }
    }

    return password.value
}

</script>

<template>
    <main>
        <div class="page">
            <div class="page-head">
                <div>
                    <h1>Password Generator</h1>
                    <p class="desc">Passwords are made in your browser and never sent anywhere.</p>
                </div>
            </div>

            <div class="segmented mode">
                <button type="button" @click="randomGenerator(); active_btn = 1" :class="{ active: active_btn === 1 }">Random</button>
                <button type="button" @click="easyGenerator(); active_btn = 2" :class="{ active: active_btn === 2 }">Easy to remember</button>
                <button type="button" @click="wordsGenerator(); active_btn = 3" :class="{ active: active_btn === 3 }">Words</button>
            </div>

            <div class="input-row output">
                <input type="text" class="password" placeholder="Enter a password" aria-label="Password" v-model="password" />
                <button class="primary" @click="active_btn === 1 ? randomGenerator() : active_btn === 2 ? easyGenerator() : wordsGenerator()">Generate</button>
            </div>

            <div class="panel options" v-if="active_btn === 1">
                <div class="checks">
                    <label class="check"><input type="checkbox" v-model="uppercase"> Uppercase</label>
                    <label class="check"><input type="checkbox" v-model="lowercase"> Lowercase</label>
                    <label class="check"><input type="checkbox" v-model="numbers"> Numbers</label>
                    <label class="check"><input type="checkbox" v-model="symbols"> Symbols</label>
                </div>
                <div class="slider">
                    <span class="label">Length</span>
                    <input type="range" min="0" max="100" v-model="lengthSlider" aria-label="Length">
                    <input type="number" min="8" max="128" step="1" v-model="length" aria-label="Length">
                </div>
            </div>

            <div class="panel options" v-if="active_btn === 2">
                <div class="checks">
                    <label class="check"><input type="checkbox" v-model="uppercase"> Uppercase</label>
                    <label class="check"><input type="checkbox" v-model="lowercase"> Lowercase</label>
                    <label class="check"><input type="checkbox" v-model="numbers"> Numbers</label>
                </div>
                <div class="slider">
                    <span class="label">Blocks</span>
                    <input type="range" min="3" max="12" v-model="block" aria-label="Blocks">
                    <input type="number" min="3" max="12" step="1" v-model="block" aria-label="Blocks">
                </div>
                <div class="slider">
                    <span class="label">Block length</span>
                    <input type="range" min="4" max="12" v-model="lngBlock" aria-label="Block length">
                    <input type="number" min="4" max="12" step="1" v-model="lngBlock" aria-label="Block length">
                </div>
            </div>

            <div class="panel options" v-if="active_btn === 3">
                <div class="checks">
                    <label class="check"><input type="checkbox" v-model="firstUpper"> First letter uppercase</label>
                    <label class="check"><input type="checkbox" v-model="numbers"> Numbers</label>
                </div>
                <div class="slider">
                    <span class="label">Words</span>
                    <input type="range" min="4" max="18" v-model="words" aria-label="Words">
                    <input type="number" min="4" max="18" step="1" v-model="words" aria-label="Words">
                </div>
            </div>
        </div>
    </main>
</template>

<style scoped>
.page {
    max-width: 720px;
}

.mode {
    margin-bottom: 16px;
}

.output input,
.output button {
    height: calc(var(--control-h) + 10px);
}

.password {
    font-family: var(--mono);
    font-size: var(--fs-lg);
}

.options {
    display: grid;
    gap: 16px;
    margin-top: 16px;
}

.checks {
    display: flex;
    flex-wrap: wrap;
    gap: 10px 20px;
}

.slider {
    display: grid;
    grid-template-columns: 120px minmax(0, 1fr) 80px;
    align-items: center;
    gap: 12px;
}

@media only screen and (max-width: 710px) {
    .slider {
        grid-template-columns: minmax(0, 1fr) 80px;
    }

    .slider .label {
        grid-column: 1 / -1;
    }
}
</style>
