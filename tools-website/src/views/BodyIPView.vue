<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRoute } from "vue-router"

function setPageTitle(title: string) {

    document.title = `${title} | Ignore Me Tools`

}
setPageTitle('IP Lookup')

const route = useRoute()

const search_ip = route.query.ip as string | undefined

const load = ref(false)
const stored_ip = ref("");
// const search = ref("")
const search = ref(search_ip ?? "");

const ip_parts = ref<string[]>([]);

const react_error = ref("");


function searchFunction(){
    ip_parts.value = search.value.split(".");

    react_error.value = "";
    if (search.value === "") {

    } else {
        stored_ip.value = search.value;
        ipvInfo.value = {
            entities: {},
            country: null,
            events: {},
            type: null,
            network: null,
            remarks: {},
            status: null,
            name: null,
            cidrs: {},
            has_data: false,
        };
        getIANA(stored_ip.value)
    }
}

async function getIANA(ip: string) {
  try {
    const response = await fetch(`https://api.tools.ignore-me.com/ips?ip=${ip}`, {
    // const response = await fetch(`http://localhost:8090/ips?ip=${ip}`, {
      method: "GET",
      headers: {
        "Content-Type": "application/json",
      },
    });

    const data = await response.json();

    if (!response.ok) {

        if (response.status === 400) {
            if (data.i_code === "IP_INVALID") {
                react_error.value = "IP_INVALID"
            }
        }

        throw new Error(`HTTP ${response.status}`);
    }

    getFromIANA(data.ip_url, ip);

    // console.log(data);
  } catch (err) {
    console.error(err);
  }
}

const ipvInfo = ref({
    entities: {},
    country: null,
    events: {},
    type: null,
    network: null,
    remarks: {},
    status: null,
    name: null,
    cidrs: {},
    has_data: false,
});

async function getFromIANA(ip_url: string, ip: string) {
    try {
        const response = await fetch(`${ip_url}ip/${ip}`);

        if (!response.ok) {

            if (response.status === 404) {
                console.log("IP not registered")
                return
            }
            throw new Error(`HTTP ${response.status}`);
        }

        const data = await response.json();

        //country
        const country = data.country;
        
        // entities by role
        const roles = [
            "registrar",
            "registrant",
            "administrative",
            "technical",
            "abuse",
            "billing",
            "reseller",
            "noc",
        ] as const;

        const entitiesByRole = roles.map(role => ({
            "role": role,
            "data": data.entities?.find((e: any) => e.roles?.includes(role)) ?? null
        }));

        const events = [
            "registration",
            "expiration",
            "last changed",
            "last update of RDAP database",
            "reinstantiation",
            "transfer",
            "deletion",
            "locked",
            "unlocked",
        ] as const;

        const eventsMap = events.map(e => ({
            name: e,
            date: data.events?.find((ev: any) => ev.eventAction === e)?.eventDate ?? null
        }));

        const remarksMap = data.remarks?.map((remark: any) => ({
            title: remark.title ?? null,
            description: remark.description ?? null,
            links: remark.links ?? null
        })) ?? [];

        const cidrsMap = data.cidr0_cidrs?.map((cidr: any) => ({
            v4prefix: cidr.v4prefix ?? null,
            v6prefix: cidr.v6prefix ?? null,
            length: cidr.length ?? null
        })) ?? [];

        ipvInfo.value = {

            entities: entitiesByRole,
            country: country,
            events: eventsMap,
            type: data.type,
            network: data.handle,
            remarks: remarksMap,
            status: data.status,
            name: data.name,
            cidrs: cidrsMap,
            has_data: true,
        };

        // console.log(data);
    } catch (err) {
        console.error(err);
    }
}

onMounted(() => {
  const search_ip = route.query.ip

  if (typeof search_ip === "string" && search_ip.trim() !== "") {
    search.value = search_ip
    searchFunction()
  }
})

</script>

<template>
    <main>
        <div class="page">
            <div class="page-head">
                <div>
                    <h1>IP Lookup</h1>
                    <p class="desc">Who an IP address belongs to: network, owner, country and contacts.</p>
                </div>
            </div>
            <form class="search input-row" @submit.prevent="searchFunction">
                <input v-model="search" type="text" name="search" placeholder="1.2.3.4 | 2001:4860:4860::1234" aria-label="IP address" maxlength="2048">
                <button class="primary">Lookup</button>
            </form>
            <div v-if="load && react_error == ''" class="loader">
                <span class="spinner" aria-label="Loading"></span>
            </div>
            <p v-if="react_error == 'IP_INVALID'" class="error err-text">It looks like the IP is invalid: {{ react_error }}</p>
            <div id="object">
                <section v-if="ipvInfo.has_data">
                        <h2>General information</h2>
                    <dl class="kv">
                            <dt>Country</dt>
                            <dd>{{ ipvInfo.country ?? "Not available" }}</dd>
                            <dt>Name</dt>
                            <dd>{{ ipvInfo.name }}</dd>
                            <dt>Network</dt>
                            <dd>{{ ipvInfo.network }}</dd>
                            <dt>Type</dt>
                            <dd>{{ ipvInfo.type }}</dd>
                        <template v-if="ipvInfo.remarks?.length">
                            <dt>Remarks</dt>
                            <dd>
                                <div v-for="remark in ipvInfo.remarks" :key="remark.title">
                                <ul>
                                    <li v-for="text in remark.description" :key="text">
                                    {{ text }}
                                    </li>
                                </ul>
                                </div>
                            </dd>
                        </template>
                            <dt>Dates</dt>
                            <dd>
                                <div
                                    class="event"
                                    v-for="event in ipvInfo.events"
                                    :key="event.name"
                                    v-show="event.date"
                                >
                                    <span class="event-name">{{ event.name }}</span>
                                    <span class="event-date">{{ event.date ?? "Not available" }}</span>
                                </div>
                            </dd>
                        <template v-if="ipvInfo.status?.length">
                            <dt>Status</dt>
                            <dd>
                                <ul>
                                <li v-for="status in ipvInfo.status" :key="status">
                                    {{ status }}
                                </li>
                                </ul>
                            </dd>
                        </template>
                        <template v-if="ipvInfo.cidrs?.length">
                            <dt>CIDRs</dt>
                            <dd>
                                <ul>
                                <li
                                    v-for="cidr in ipvInfo.cidrs"
                                    :key="`${cidr.v4prefix ?? cidr.v6prefix}-${cidr.length}`"
                                >
                                    {{ cidr.v4prefix ?? cidr.v6prefix }}/{{ cidr.length }}
                                </li>
                                </ul>
                            </dd>
                        </template>
                    </dl>
                </section>
                <section v-for="entitie in ipvInfo.entities" :key="entitie.role"> 
                        <h2>{{ entitie.role }}</h2>
                    <dl class="kv">
                            <dt>Name</dt>
                            <dd>{{ entitie.data?.vcardArray?.[1]?.find(v => v[0] === 'fn')?.[3] }}</dd>
                            <dt>Handle</dt>
                            <dd>{{ entitie.data?.handle }}</dd>
                            <dt>About</dt>
                            <dd>
                                <ul>
                                    <li v-for="link in entitie.data?.links" :key="link.href">
                                        {{ link.href ?? "Not available" }}
                                    </li>
                                    <li v-for="link in entitie.data?.links" :key="link.value">
                                        {{ link.value ?? "Not available" }}
                                    </li>
                                </ul>
                            </dd>
                    </dl>
                </section>
            </div>
        </div>
    </main>
</template>

<style scoped>
.search {
    max-width: 640px;
}

.error {
    margin-top: 8px;
}

.loader {
    margin-top: 24px;
}

dd ul {
    margin: 0;
    padding: 0;
    list-style: none;
}

.event {
    display: flex;
    gap: 12px;
}

.event-name {
    min-width: 140px;
    color: var(--muted);
}
</style>
