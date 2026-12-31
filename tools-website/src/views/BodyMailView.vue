<script setup lang="ts">
import { ref, computed } from 'vue'

document.title = 'Mail Check | Ignore Me Tools'

const API = import.meta.env.DEV ? 'http://localhost:8090' : 'https://api.tools.ignore-me.com'

type Level = 'error' | 'warning' | 'success' | 'info'
type Check = 'mx' | 'spf' | 'dmarc' | 'dkim'
interface Finding { level: Level, domain: string, message: string }
interface SMTPResult { reachable: boolean, banner: string, starttls: boolean, tls_version: string, cert_valid: boolean, cert_expiry: string }
interface MXHost { host: string, priority: number, ips: string[], ptr: string, smtp: SMTPResult | null }
interface SPFNode { domain: string, via: string, record: string, lookups: number, children: SPFNode[] }
interface DKIMKey { selector: string, record: string, key_type: string, bits: number }
interface Reports {
    mx: { hosts: MXHost[], findings: Finding[] }
    spf: { lookups: number, void_lookups: number, tree: SPFNode, findings: Finding[] }
    dmarc: { source: string, record: string, findings: Finding[] }
    dkim: { tried: number, keys: DKIMKey[], findings: Finding[] }
}

const checks: { key: Check, title: string }[] = [
    { key: 'mx', title: 'Mail servers' },
    { key: 'spf', title: 'SPF' },
    { key: 'dmarc', title: 'DMARC' },
    { key: 'dkim', title: 'DKIM' },
]
const levelNames: Record<Level, string> = { error: 'Problem', warning: 'Warning', success: 'OK', info: 'Note' }
const levelOrder: Level[] = ['error', 'warning', 'success', 'info']
const badge: Record<Level, string> = { error: 'err', warning: 'warn', success: 'ok', info: '' }

const search = ref('')
const selector = ref('')
const domain = ref('')
const react_error = ref('')
const reports = ref<Partial<Reports>>({})
const state = ref<Partial<Record<Check, 'loading' | 'failed'>>>({})
let run = 0

// Every SPF record in include order, with its depth for indentation.
const tree = computed(() => {
    const rows: (SPFNode & { depth: number })[] = []
    const walk = (node: SPFNode, depth: number) => {
        rows.push({ ...node, depth })
        node.children.forEach(child => walk(child, depth + 1))
    }
    if (reports.value.spf) walk(reports.value.spf.tree, 0)
    return rows
})

function sorted(findings: Finding[]) {
    return [...findings].sort((a, b) => levelOrder.indexOf(a.level) - levelOrder.indexOf(b.level))
}

function summary(check: Check): { text: string, level: Level } {
    if (state.value[check] === 'loading') return { text: 'Checking…', level: 'info' }
    if (state.value[check] === 'failed') return { text: 'Check failed', level: 'error' }
    const findings = reports.value[check]?.findings ?? []
    const errors = findings.filter(f => f.level === 'error').length
    const warnings = findings.filter(f => f.level === 'warning').length
    if (!errors && !warnings) return { text: 'OK', level: 'success' }
    const parts = []
    if (errors) parts.push(`${errors} ${errors == 1 ? 'problem' : 'problems'}`)
    if (warnings) parts.push(`${warnings} ${warnings == 1 ? 'warning' : 'warnings'}`)
    return { text: parts.join(' · '), level: errors ? 'error' : 'warning' }
}

function smtpLine(s: SMTPResult) {
    if (!s.reachable) return 'Port 25: not reachable'
    if (!s.banner.startsWith('220')) return 'Port 25: refuses mail'
    if (!s.starttls) return 'Port 25: answers, no STARTTLS'
    if (!s.tls_version) return 'Port 25: answers, STARTTLS failed'
    return `Port 25: answers · STARTTLS ${s.tls_version} · certificate ${s.cert_valid ? 'valid' : 'invalid'} until ${s.cert_expiry}`
}

function scrollTo(id: string) {
    document.getElementById(id)?.scrollIntoView({ behavior: 'smooth' })
}

// Accepts "example.com", "https://example.com/page" or "user@example.com"; IDNs become punycode.
function toDomain(input: string): string {
    const host = input.trim().replace(/^[a-z][a-z0-9+.-]*:\/\//i, '').split(/[/?#]/)[0] ?? ''
    try {
        return new URL(`http://${host.slice(host.lastIndexOf('@') + 1)}`).hostname.replace(/\.$/, '')
    } catch {
        return ''
    }
}

async function searchFunction() {
    react_error.value = ''
    if (search.value.trim() === '') return
    const d = toDomain(search.value)
    if (!d.includes('.')) {
        react_error.value = 'DOMAIN_INVALID'
        return
    }
    search.value = domain.value = d
    reports.value = {}
    const current = ++run // results of an older search must not overwrite this one
    const params = new URLSearchParams({ domain: d, selector: selector.value.trim() })

    await Promise.all(checks.map(async ({ key }) => {
        state.value[key] = 'loading'
        try {
            const data = await (await fetch(`${API}/mail?type=${key}&${params}`)).json()
            if (current !== run) return
            if (!data.success) throw new Error(data.i_code)
            reports.value[key] = data[key]
            delete state.value[key]
        } catch {
            if (current === run) state.value[key] = 'failed'
        }
    }))
}
</script>

<template>
    <main>
        <div class="page">
            <div class="page-head">
                <div>
                    <h1>Mail Check</h1>
                    <p class="desc">Checks the mail servers, SPF, DMARC and DKIM of a domain. All lookups run on our server, your browser only talks to ignore-me.com.</p>
                </div>
            </div>

            <form class="search" @submit.prevent="searchFunction">
                <div class="input-row">
                    <input v-model="search" type="text" name="search" placeholder="ignore-me.com" aria-label="Domain" maxlength="2048">
                    <button class="primary">Check</button>
                </div>
                <label class="field">
                    <span class="label">DKIM selector (optional)</span>
                    <input v-model="selector" type="text" name="selector" placeholder="e.g. google, selector1" maxlength="200">
                </label>
            </form>
            <p v-if="react_error == 'DOMAIN_INVALID'" class="err-text error">Please enter a valid Domain: {{ react_error }}</p>

            <template v-if="domain">
                <h2>{{ domain }}</h2>
                <dl class="kv">
                    <template v-for="c in checks" :key="c.key">
                        <dt>{{ c.title }}</dt>
                        <dd>
                            <a :href="`#${c.key}`" @click.prevent="scrollTo(c.key)">
                                <span class="badge" :class="badge[summary(c.key).level]">{{ summary(c.key).text }}</span>
                            </a>
                        </dd>
                    </template>
                </dl>

                <section v-for="c in checks" :key="c.key" :id="c.key">
                    <h2>{{ c.title }}</h2>

                    <span v-if="state[c.key] === 'loading'" class="spinner" aria-label="Checking"></span>
                    <p v-else-if="state[c.key] === 'failed'" class="err-text">The check failed, please try again: LOOKUP_FAILED</p>

                    <dl v-else-if="reports[c.key]" class="kv">
                        <template v-if="c.key === 'mx' && reports.mx">
                            <template v-for="h in reports.mx.hosts" :key="h.host">
                                <dt>{{ h.priority }} {{ h.host }}</dt>
                                <dd>
                                    {{ h.ips.join(', ') || 'No address' }}
                                    <span class="meta" v-if="h.ptr">Reverse DNS: {{ h.ptr }}</span>
                                    <span class="meta" v-if="h.smtp">{{ smtpLine(h.smtp) }}</span>
                                </dd>
                            </template>
                        </template>

                        <template v-if="c.key === 'spf' && reports.spf">
                            <dt>Record</dt>
                            <dd class="record">{{ reports.spf.tree.record || 'None' }}</dd>
                            <template v-if="reports.spf.tree.record">
                                <dt>DNS lookups</dt>
                                <dd>{{ reports.spf.lookups }} / 10</dd>
                                <dt>Void lookups</dt>
                                <dd>{{ reports.spf.void_lookups }} / 2</dd>
                            </template>
                        </template>

                        <template v-if="c.key === 'dmarc' && reports.dmarc">
                            <dt>Record</dt>
                            <dd class="record">{{ reports.dmarc.record || 'None' }}</dd>
                            <template v-if="reports.dmarc.source && reports.dmarc.source != domain">
                                <dt>Inherited from</dt>
                                <dd>_dmarc.{{ reports.dmarc.source }}</dd>
                            </template>
                        </template>

                        <template v-if="c.key === 'dkim' && reports.dkim">
                            <template v-for="k in reports.dkim.keys" :key="k.selector">
                                <dt>{{ k.selector }}</dt>
                                <dd>
                                    {{ k.key_type.toUpperCase() }}{{ k.bits ? ` ${k.bits}-bit` : '' }}
                                    <details>
                                        <summary>Record</summary>
                                        <span class="record">{{ k.record }}</span>
                                    </details>
                                </dd>
                            </template>
                            <template v-if="!reports.dkim.keys.length">
                                <dt>Keys</dt>
                                <dd>None found on {{ reports.dkim.tried }} selectors</dd>
                            </template>
                        </template>

                        <template v-for="(f, i) in sorted(reports[c.key]?.findings ?? [])" :key="i">
                            <dt><span class="badge" :class="badge[f.level]">{{ levelNames[f.level] }}</span></dt>
                            <dd>
                                {{ f.message }}
                                <span class="meta" v-if="f.domain != domain && !f.message.includes(f.domain)">{{ f.domain }}</span>
                            </dd>
                        </template>
                    </dl>

                    <template v-if="c.key === 'spf' && state.spf === undefined && tree.length > 1">
                        <h3>Lookup tree</h3>
                        <dl class="kv">
                            <template v-for="(node, i) in tree" :key="i">
                                <dt :style="{ paddingLeft: `${node.depth * 16}px` }">{{ node.domain }}</dt>
                                <dd>
                                    <span class="record">{{ node.record || 'No SPF record' }}</span>
                                    <span class="meta">{{ node.via }} · {{ node.lookups }} {{ node.lookups == 1 ? 'lookup' : 'lookups' }}</span>
                                </dd>
                            </template>
                        </dl>
                    </template>
                </section>
            </template>
        </div>
    </main>
</template>

<style scoped>
.search {
    display: grid;
    gap: 12px;
    max-width: 640px;
}

.error {
    margin-top: 8px;
}

section {
    scroll-margin-top: 24px;
}

h3 {
    margin-top: 24px;
}

dd a {
    text-decoration: none;
}

.meta {
    display: block;
    font-size: var(--fs-sm);
    color: var(--muted);
}

.record {
    font-family: var(--mono);
}
</style>
