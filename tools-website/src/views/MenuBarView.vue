<script setup lang="ts">
import { ref, computed, watchEffect, onMounted, onUnmounted } from 'vue'
import { onClickOutside, onKeyStroke } from '@vueuse/core'

function setPageTitle(title: string) {

    if (title == '') {
        document.title =  `Ignore Me Tools`
    } else {
        document.title = `${title} | Ignore Me Tools`
    }
}

const groups = [
    { name: 'Network', tools: [
        { name: 'MyIP', to: '/myip' },
        { name: 'Domain Lookup', to: '/domain-lookup' },
        { name: 'IP Lookup', to: '/ip-lookup' },
        { name: 'Mail Check', to: '/mail' },
    ] },
    { name: 'Generators', tools: [
        { name: 'Password Generator', to: '/pasw-gen' },
        { name: 'QR Code Generator', to: '/qrcode' },
    ] },
    { name: 'Files', tools: [
        { name: 'SVG to Favicon', to: '/svgtofav' },
        { name: 'PDF Workbench', to: '/pdf' },
    ] },
]

const menu = ref(false)

function switchMenu(value?: boolean){
    if (value == false){
        menu.value = false
    } else if (value == true) {
        menu.value = true
    } else{
        menu.value = !menu.value
    }
}

const screenWidth = ref(window.innerWidth)
const wide = computed(() => screenWidth.value > 1050)

function updateScreenSize() {
  screenWidth.value = window.innerWidth
}

onMounted(() => {
  window.addEventListener('resize', updateScreenSize)
})

onUnmounted(() => {
  window.removeEventListener('resize', updateScreenSize)
})

const menuRef = ref<HTMLElement | null>(null)

onClickOutside(menuRef, () => {
    menu.value = false
})

onKeyStroke('Escape', () => switchMenu(false))

// Accessible theme: bigger sans-serif text and stronger contrast, remembered on this device only
const accessible = ref(localStorage.getItem('theme') === 'accessible')

watchEffect(() => {
    if (accessible.value) {
        document.documentElement.dataset.theme = 'accessible'
        localStorage.setItem('theme', 'accessible')
    } else {
        delete document.documentElement.dataset.theme
        localStorage.removeItem('theme')
    }
})

// Text color, part of the accessible theme: fixed choices that all stay readable on black. '' keeps white.
const textColors = [
    { name: 'Default', value: '' },
    { name: 'Cream', value: '#f2e5c6' },
    { name: 'Yellow', value: '#ffe27a' },
    { name: 'Green', value: '#c2f5c2' },
]
const storedColor = localStorage.getItem('text-color') ?? ''
const textColor = ref(textColors.some(c => c.value === storedColor) ? storedColor : '')

watchEffect(() => {
    if (textColor.value) localStorage.setItem('text-color', textColor.value)
    else localStorage.removeItem('text-color')

    // only the accessible theme uses it; the choice is kept for the next time it is turned on
    if (accessible.value && textColor.value) document.documentElement.style.setProperty('--text', textColor.value)
    else document.documentElement.style.removeProperty('--text')
})

</script>

<template>
    <header ref="menuRef">
        <div class="top">
            <router-link to="/" class="wordmark" @click="setPageTitle(''), switchMenu(false)">
                Ignore Me <span>Tools</span>
            </router-link>
            <button id="menu-button" type="button" aria-controls="menu-list" :aria-expanded="menu" :aria-label="menu ? 'Close menu' : 'Open menu'" @click="switchMenu()">
                <svg v-if="!menu" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
                    <path fill-rule="evenodd" d="M2.5 12a.5.5 0 0 1 .5-.5h10a.5.5 0 0 1 0 1H3a.5.5 0 0 1-.5-.5m0-4a.5.5 0 0 1 .5-.5h10a.5.5 0 0 1 0 1H3a.5.5 0 0 1-.5-.5m0-4a.5.5 0 0 1 .5-.5h10a.5.5 0 0 1 0 1H3a.5.5 0 0 1-.5-.5"/>
                </svg>
                <svg v-else xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
                    <path d="M4.646 4.646a.5.5 0 0 1 .708 0L8 7.293l2.646-2.647a.5.5 0 0 1 .708.708L8.707 8l2.647 2.646a.5.5 0 0 1-.708.708L8 8.707l-2.646 2.647a.5.5 0 0 1-.708-.708L7.293 8 4.646 5.354a.5.5 0 0 1 0-.708"/>
                </svg>
            </button>
        </div>

        <div id="menu-list" class="menu" v-show="menu || wide">
            <nav aria-label="Tools">
                <template v-for="group in groups" :key="group.name">
                    <p class="group">{{ group.name }}</p>
                    <ul>
                        <li v-for="tool in group.tools" :key="tool.to">
                            <router-link :to="tool.to" @click="switchMenu(false)">{{ tool.name }}</router-link>
                        </li>
                    </ul>
                </template>
            </nav>

            <footer>
                <button type="button" class="theme" :aria-pressed="accessible" @click="accessible = !accessible">
                    Accessible theme: {{ accessible ? 'on' : 'off' }}
                </button>
                <label v-if="accessible" class="text-color">
                    Text color
                    <select v-model="textColor">
                        <option v-for="c in textColors" :key="c.name" :value="c.value">{{ c.name }}</option>
                    </select>
                </label>
                <a href="/" target="_blank">Ignore Me</a>
                <a href="/privacy" target="_blank">Privacy Policy</a>
                <a href="/impress" target="_blank">Impressum</a>
                <a href="mailto:contact.tools@ignore-me.com" target="_blank">Contact</a>
                <a href="https://open-kijuxi.com/Ignore-Me/tools/src/branch/v1.1.0" target="_blank">v1.1.0</a>
                <span>© 2026 Endjunjor | All Rights Reserved</span>
            </footer>
        </div>
    </header>
</template>

<style scoped>
header {
    z-index: 99;
    float: left;

    display: flex;
    flex-direction: column;

    width: var(--sidebar-w);
    height: 100vh;
    padding: 20px 12px 14px;
    overflow-y: auto;

    background-color: var(--bg);
    border-right: 1px solid var(--border);
}

.top {
    display: flex;
    align-items: center;
    justify-content: space-between;
}

.wordmark {
    display: inline-flex;
    align-items: baseline;
    gap: 6px;
    padding: 4px 8px;

    font-size: var(--fs);
    font-weight: 600;
    text-decoration: none;
    color: var(--text);
}

.wordmark span {
    font-size: var(--fs-xs);
    font-weight: 400;
    color: var(--muted);
}

#menu-button {
    display: none;
}


/*
|--------------------------------------------------------------------------
| Navigation
|--------------------------------------------------------------------------
*/

.menu {
    display: flex;
    flex: 1;
    flex-direction: column;
}

nav {
    margin-top: 6px;
}

.group {
    margin: 18px 8px 6px;
    font-size: var(--fs-xs);
    color: var(--muted);
}

ul {
    display: grid;
    gap: 2px;
    margin: 0;
    padding: 0;
    list-style: none;
}

nav a {
    display: block;
    padding: 5px 8px;

    text-decoration: none;
    color: var(--text-2);

    border-radius: var(--radius);
}

nav a:hover {
    color: var(--text);
    background-color: var(--hover);
}

nav a.router-link-active {
    color: var(--text);
    background-color: var(--active);
}


/*
|--------------------------------------------------------------------------
| Footer
|--------------------------------------------------------------------------
*/

footer {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 10px;
    margin-top: auto;
    padding: 24px 8px 0;

    font-size: var(--fs-xs);
    color: var(--faint);
}

footer a {
    text-decoration: none;
    color: var(--muted);
}

footer a:hover {
    color: var(--text);
    text-decoration: underline;
}

:root[data-theme="accessible"] footer a {
    color: var(--link);
    text-decoration: underline;
}

footer .theme {
    width: 100%;
    margin-bottom: 8px;
    justify-content: flex-start;
    font-size: var(--fs-xs);
    color: var(--text-2);
}

footer .text-color {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    margin-bottom: 8px;
    color: var(--text-2);
}

footer .text-color select {
    flex: 1;
    font-size: var(--fs-xs);
}


/*
|--------------------------------------------------------------------------
| Small screens: a bar along the top, the menu opens below it
|--------------------------------------------------------------------------
*/

@media only screen and (max-width: 1050px) {
    header {
        position: absolute;
        top: 0;
        left: 0;
        right: 0;
        float: none;

        width: 100%;
        height: auto;
        padding: 0;
        overflow: visible;

        border-right: none;
        border-bottom: 1px solid var(--border);
    }

    .top {
        height: 48px;
        padding: 0 4px 0 12px;
    }

    #menu-button {
        display: inline-flex;
        width: 44px;
        height: 44px;
        padding: 0;
        border: none;
    }

    #menu-button svg {
        width: 26px;
        height: 26px;
    }

    .menu {
        max-height: calc(100vh - 49px);
        padding: 0 12px 16px;
        overflow-y: auto;
        border-top: 1px solid var(--border);
    }

    nav a {
        padding: 10px 8px;
    }
}
</style>
