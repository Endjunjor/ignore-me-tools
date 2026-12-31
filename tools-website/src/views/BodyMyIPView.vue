<script setup lang="ts">
import { ref, onMounted } from 'vue'

function setPageTitle(title: string) {

    document.title = `${title} | Ignore Me Tools`

}
setPageTitle('MyIP')

interface IPresponse {
  success: boolean
  caller_ip: string
  ip_type: string
  time: string
  host: string
  origin: string
}

const ipv6_data = ref<IPresponse>({
  success: false,
  caller_ip: "",
  ip_type: "",
  time: "",
  host: "",
  origin: "",
})

const ipv4_data = ref<IPresponse>({
  success: false,
  caller_ip: "",
  ip_type: "",
  time: "",
  host: "",
  origin: "",
})

async function ipv4() {
  try {
    const response = await fetch("https://ipv4.myip.tools.ignore-me.com/", {
    // const response = await fetch("http://localhost:8090/", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
      },
      body: JSON.stringify({
      }),
    });

    if (!response.ok) {
      throw new Error(`HTTP ${response.status}`);
    }

    const data = await response.json();
    ipv4_data.value = data as IPresponse;

    getIANA(data.caller_ip);

    // console.log(data);
  } catch (err) {
    console.error(err);
  }
}

async function ipv6() {
  try {
    const response = await fetch("https://ipv6.myip.tools.ignore-me.com/", {
    // const response = await fetch("http://localhost:8090/", {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
      },
      body: JSON.stringify({
      }),
    });

    if (!response.ok) {
      throw new Error(`HTTP ${response.status}`);
    }

    const data = await response.json();
    ipv6_data.value = data as IPresponse;

    getIANA(data.caller_ip);

    // console.log(data);
  } catch (err) {
    console.error(err);
  }
}

ipv4();
ipv6();

const text = ref('. . .')

onMounted(() => {
  setTimeout(() => {
    text.value = ''
  }, 5000) // 5 seconds
})

const map = ref(false)


async function getIANA(ip: string) {
  try {
    const response = await fetch(`https://api.tools.ignore-me.com/ips?ip=${ip}`, {
    // const response = await fetch(`http://localhost:8090/ips?ip=${ip}`, {
      method: "GET",
      headers: {
        "Content-Type": "application/json",
      },
    });

    if (!response.ok) {
      throw new Error(`HTTP ${response.status}`);
    }

    const data = await response.json();

    getFromIANA(data.ip_url, ip);

    // console.log(data);
  } catch (err) {
    console.error(err);
  }
}

const ipv4Info = ref({
  entities: {},
  country: null,
  events: {},
});

const ipv6Info = ref({
  entities: {},
  country: null,
  events: {},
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

        if (data.ipVersion == "v4") {
            ipv4Info.value = {
                entities: entitiesByRole,
                country: country,
                events: eventsMap,
            };
        } else {
            ipv6Info.value = {
                entities: entitiesByRole,
                country: country,
                events: eventsMap,
            };
        }

        // console.log(data);
    } catch (err) {
        console.error(err);
    }
}

const switchState = ref('');

</script>

<template>
    <main>
        <div class="page">
            <div class="page-head">
                <div>
                    <h1>MyIP</h1>
                    <p class="desc">Your public IPv4 and IPv6 address, and who they belong to.</p>
                </div>
            </div>
            <dl class="kv">
                    <dt>IPv4</dt>
                    <dd>
                        <a v-if="ipv4_data.success" v-bind:href="'/ip-lookup?ip=' + ipv4_data.caller_ip">{{ ipv4_data.caller_ip }}</a>
                        <template v-if="!ipv4_data.success ">
                            <template v-if="text == '' ">No IPv4 found</template>
                            <span v-if="text != '' " class="loading"><span>.</span><span>.</span><span>.</span></span>
                        </template>
                    </dd>
                    <dt>IPv6</dt>
                    <dd>
                        <a v-if="ipv6_data.success" v-bind:href="'/ip-lookup?ip=' + ipv6_data.caller_ip">{{ ipv6_data.caller_ip }}</a>
                        <template v-if="!ipv6_data.success ">
                            <template v-if="text == '' ">No IPv6 found</template>
                            <span v-if="text != '' " class="loading"><span>.</span><span>.</span><span>.</span></span>
                        </template>
                    </dd>
                </dl>
            <div id="switch" class="tabs" v-if="ipv4_data.success || ipv6_data.success">
                <button type="button" v-on:click="switchState = 'v4'" :class="{ active: switchState === 'v4' }" v-if="ipv4_data.success">IPv4 data sheet</button>
                <button type="button" v-on:click="switchState = 'v6'" :class="{ active: switchState === 'v6' }" v-if="ipv6_data.success">IPv6 data sheet</button>
            </div>
            <div id="object" v-if="switchState === 'v4' && ipv4_data.success">
                <section v-if="ipv4Info.country != null">
                        <h2>General information</h2>
                    <dl class="kv">
                            <dt>Country</dt>
                            <dd>{{ ipv4Info.country }}</dd>
                    </dl>
                </section>
                <section v-for="entitie in ipv4Info.entities" :key="entitie.role"> 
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
            <div id="object" v-if="switchState === 'v6' && ipv6_data.success">
                <section v-if="ipv6Info.country != null">
                        <h2>General information</h2>
                    <dl class="kv">
                            <dt>Country</dt>
                            <dd>{{ ipv6Info.country }}</dd>
                    </dl>
                </section>
                <section v-for="entitie in ipv6Info.entities" :key="entitie.role"> 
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
            <div id="info-page" v-if="true != true">
                <div id="data">
                    <table>
                        <tr>
                            <td>ISP:</td>
                            <th>Ignore Me Private Connection</th>
                        </tr>
                        <tr>
                            <td>City:</td>
                            <th>Dinslaken</th>
                        </tr>
                        <tr>
                            <td>Region:</td>
                            <th>Nordrhein-Westfalen</th>
                        </tr>
                        <tr>
                            <td>Country:</td>
                            <th>Germnay</th>
                        </tr>
                    </table>
                </div>
                <div id="map" v-if="!map">
                    <h2>External Map</h2>
                    <p>This map is provided by OpenStreetMap.</p>
                    <p>Loading it will contact a third-party server and may reveal your IP address.</p>
                    <a v-on:click="map = true">Load Map</a>
                </div>
                <div id="map" v-if="map">
                    <iframe 
                        width="300"
                        height="200"
                        frameborder="0"
                        scrolling="no"
                        marginheight="0"
                        marginwidth="0"
                        loading="lazy"
                        src="https://www.openstreetmap.org/export/embed.html?bbox=13.35,52.49,13.45,52.55&layer=maptiler_omt&marker=52.520008,13.404954">
                    </iframe>
                </div>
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

.tabs {
    margin-top: 32px;
}

.loading span {
    opacity: 0.2;
    animation: pulse 1.2s infinite;
}

.loading span:nth-child(2) {
    animation-delay: 0.2s;
}

.loading span:nth-child(3) {
    animation-delay: 0.4s;
}

@keyframes pulse {
    0%, 100% {
        opacity: 0.2;
    }

    50% {
        opacity: 1;
    }
}
</style>
