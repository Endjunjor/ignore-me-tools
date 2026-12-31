<script setup lang="ts">
import { ref, computed } from 'vue'

function setPageTitle(title: string) {

    document.title = `${title} | Ignore Me Tools`
}
setPageTitle('Domain Lookup')

const load = ref(false)

// const search = ref("")
const search = ref("");

const domain_parts = ref<string[]>([]);
const domain = ref("");
const domain_tld = ref("");

const react_error = ref("");

const tld_url = ref("");

const tldInfo = ref({
  entities: {},
  status: {},
  nameservers: [],
  secureDNS: {},
  domain: {
    ldhName: "",
    handle: "",
  },
  events: {},
});

const tldWhoIS = ref({
  entities: {},
  status: {},
  nameservers: [],
  secureDNS: {},
  domain: {
    ldhName: "",
    registrarIanaId: "",
    nameservers: [],
  },
  events: {},
});


function searchFunction(){
    domain_parts.value = search.value.split(".");

    react_error.value = "";
    if (domain_parts.value.length > 2){
        domain.value = search.value;
        domain_tld.value = domain_parts.value.slice(-1).join(".");
        tldInfo.value = {
            entities: {},
            status: {},
            nameservers: [],
            secureDNS: {},
            domain: {
                ldhName: "",
                handle: "",
            },
            events: {},
        };
        tldWhoIS.value = {
            entities: {},
            status: {},
            nameservers: [],
            secureDNS: {},
            domain: {
                ldhName: "",
                registrarIanaId: "",
                nameservers: [],
            },
            events: {},
        };
        getTLD(domain_tld.value)
    } 
    else if (domain_parts.value.length === 2) {
        domain.value = search.value;
        domain_tld.value = domain_parts.value[1] ?? "";
        tldInfo.value = {
            entities: {},
            status: {},
            nameservers: [],
            secureDNS: {},
            domain: {
                ldhName: "",
                handle: "",
            },
            events: {},
        };
        tldWhoIS.value = {
            entities: {},
            status: {},
            nameservers: [],
            secureDNS: {},
            domain: {
                ldhName: "",
                registrarIanaId: "",
                nameservers: [],
            },
            events: {},
        };
        getTLD(domain_tld.value)
    } else if (search.value === "") {

    } else {
        react_error.value = "TLD_INVALID"
    }
}

async function getTLD(tld: string) {
    load.value = true
    
    const response = await fetch(`https://api.tools.ignore-me.com/domains?tld=${tld}`, {
    // const response = await fetch(`http://localhost:8090/domains?tld=${tld}`, {
        method: "GET",
        headers: {
        "Content-Type": "application/json",
        },
    });

    if (response.status === 404) {

        const whoisResult = await getWHOIS();
        if (whoisResult) {
            load.value = false
            return;
        }

        const data = await response.json();

        if (data.i_code === "TLD_NOT_FOUND") {
            react_error.value = "TLD_NOT_FOUND"
            console.log(data)
            return
        }

    }

    const data = await response.json();
    // ipv6_data.value = data as IPresponse;

    tld_url.value = data.tld_url ?? "";
    getFromTLD(tld_url.value)

    load.value = false

}

const tld_data = ref<Record<string, any>>({});
const rgs_data = ref<Record<string, any>>({});

async function getFromTLD(tld_url: string) {
    try {
        const response = await fetch(`${tld_url}domain/${domain.value}`);

        if (!response.ok) {

            if (response.status === 404) {
                react_error.value = "TLD_NOT_REGISTERED"
                console.log("TLD not registered")
                return
            }
            throw new Error(`HTTP ${response.status}`);
        }

        const data = await response.json();

        if (data.i_code === "TLD_NOT_FOUND") {
            react_error.value = "TLD_NOT_FOUND"
            console.log("TLD not found")
            return
        }

        // console.log(data);

        // entities by role
        const roles = [
            "registrar",
            "registrant",
            "administrative",
            "technical",
            "abuse",
            "billing",
            "reseller",
        ] as const;

        const entitiesByRole = roles.map(role => ({
            "role": role,
            "data": data.entities?.find((e: any) => e.roles?.includes(role)) ?? null
        }));

        // status
        const status = [
            "client transfer prohibited",
            "client update prohibited",
            "client delete prohibited",
        ] as const;


        const statusMap = status.map(s => ({
            name: s,
            enabled: data.status?.includes(s) ?? false,
        }));


        for (const [s, value] of Object.entries(statusMap)) {
        }

        // nameservers
        const nameservers = data.nameservers ?? [];

        // dsData
        const secureDNS = data.secureDNS ?? {};

        // ldhName
        const ldhName = data.ldhName ?? "";

        // handle
        const handle = data.handle ?? "";

        // events
        const events = [
            "registration",
            "expiration",
            "last changed",
            "last update of RDAP database",
            "reinstantiation",
            "transfer",
            "deletion",
            "reregistration",
            "locked",
            "unlocked",
            "available",
            "deleted",
        ] as const;

        const eventsMap = events.map(e => ({
            name: e,
            date: data.events?.find((ev: any) => ev.eventAction === e)?.eventDate ?? null
        }));

        tldInfo.value = {
            entities: entitiesByRole,
            status: statusMap,
            nameservers: nameservers,
            secureDNS: secureDNS,
            domain: {
                ldhName: ldhName,
                handle: handle,
            },
            events: eventsMap,
        };
    } catch (err) {
        console.error(err);
    }
}

async function getFromRegistrar(tld_url: string) {
  try {
    const response = await fetch(`${tld_url}domain/${domain.value}`);

    if (!response.ok) {
      throw new Error(`HTTP ${response.status}`);
    }

    const data = await response.json();
    rgs_data.value = data ?? {};

    // console.log(data);
  } catch (err) {
    console.error(err);
  }
}

// WHO IS ALTERNATIVE
async function getWHOIS(): Promise<boolean> {
    load.value = true
    
    const response = await fetch(`https://api.tools.ignore-me.com/whois?domain=${domain.value}`, {
    // const response = await fetch(`http://localhost:8090/whois?domain=${domain.value}`, {
        method: "GET",
        headers: {
        "Content-Type": "application/json",
        },
    });
    
    // console.log(response)

    if (response.status === 404) {

        const data = await response.json();
        console.log(data)

        if (data.i_code === "WHOIS_SERVER_NOT_FOUND") {
            react_error.value = "WHOIS_SERVER_NOT_FOUND"
            console.log(data)
            return false
        } else if (data.i_code === "WHOIS_LOOKUP_FAILED") {
            react_error.value = "WHOIS_LOOKUP_FAILED"
            console.log(data)
            return false
        }

    }

    const data = await response.json();

    // tldWhoIS.value = data ?? {};

    tldWhoIS.value = {
            entities: [
                {
                    "role": "admin",
                    "data": {
                        "city": data.whois['Admin City'] ?? "",
                        "postalCode": data.whois['Admin Postal Code'] ?? "",
                        "state": data.whois['Admin State/Province'] ?? "",
                        "country": data.whois['Admin Country'] ?? "",
                        "email": data.whois['Admin Email'] ?? "",
                        "fax": data.whois['Admin Fax'] ?? "",
                        "name": data.whois['Admin Name'] ?? "",
                        "organization": data.whois['Admin Organization'] ?? "",
                        "phone": data.whois['Admin Phone'] ?? "",

                        "name1": data.whois['Admin'] ?? "",
                        "abuseEmail": data.whois['Admin Abuse Contact Email'] ?? "",
                        "abusePhone": data.whois['Admin Abuse Contact Phone'] ?? "",
                        "ianaId": data.whois['Admin IANA ID'] ?? "",
                        "url": data.whois['Admin URL'] ?? "",
                    }
                },
                {
                    "role": "registrant",
                    "data": {
                        "city": data.whois['Registrant City'] ?? "",
                        "postalCode": data.whois['Registrant Postal Code'] ?? "",
                        "state": data.whois['Registrant State/Province'] ?? "",
                        "country": data.whois['Registrant Country'] ?? "",
                        "email": data.whois['Registrant Email'] ?? "",
                        "fax": data.whois['Registrant Fax'] ?? "",
                        "name": data.whois['Registrant Name'] ?? "",
                        "organization": data.whois['Registrant Organization'] ?? "",
                        "phone": data.whois['Registrant Phone'] ?? "",

                        "name1": data.whois['Registrant'] ?? "",
                        "abuseEmail": data.whois['Registrant Abuse Contact Email'] ?? "",
                        "abusePhone": data.whois['Registrant Abuse Contact Phone'] ?? "",
                        "ianaId": data.whois['Registrant IANA ID'] ?? "",
                        "url": data.whois['Registrant URL'] ?? "",
                    }
                },
                {
                    "role": "registrar",
                    "data": {
                        "city": data.whois['Registrar City'] ?? "",
                        "postalCode": data.whois['Registrar Postal Code'] ?? "",
                        "state": data.whois['Registrar State'] ?? "",
                        "country": data.whois['Registrar Country'] ?? "",
                        "email": data.whois['Registrar Email'] ?? "",
                        "fax": data.whois['Registrar Fax'] ?? "",
                        "name": data.whois['Registrar Name'] ?? "",
                        "organization": data.whois['Registrar Organization'] ?? "",
                        "phone": data.whois['Registrar Phone'] ?? "",

                        "name1": data.whois['Registrar'] ?? "",
                        "abuseEmail": data.whois['Registrar Abuse Contact Email'] ?? "",
                        "abusePhone": data.whois['Registrar Abuse Contact Phone'] ?? "",
                        "ianaId": data.whois['Registrar IANA ID'] ?? "",
                        "url": data.whois['Registrar URL'] ?? "",
                    }
                },
                {
                    "role": "technical",
                    "data": {
                        "city": data.whois['Tech City'] ?? "",
                        "postalCode": data.whois['Tech Postal Code'] ?? "",
                        "state": data.whois['Tech State'] ?? "",
                        "country": data.whois['Tech Country'] ?? "",
                        "email": data.whois['Tech Email'] ?? "",
                        "fax": data.whois['Tech Fax'] ?? "",
                        "name": data.whois['Tech Name'] ?? "",
                        "organization": data.whois['Tech Organization'] ?? "",
                        "phone": data.whois['Tech Phone'] ?? "",

                        "name1": data.whois['Tech'] ?? "",
                        "abuseEmail": data.whois['Tech Abuse Contact Email'] ?? "",
                        "abusePhone": data.whois['Tech Abuse Contact Phone'] ?? "",
                        "ianaId": data.whois['Tech IANA ID'] ?? "",
                        "url": data.whois['Tech URL'] ?? "",
                    }
                },
                {
                    "role": "abuse",
                    "data": {
                        "city": data.whois['Abuse City'] ?? "",
                        "postalCode": data.whois['Abuse Postal Code'] ?? "",
                        "state": data.whois['Abuse State'] ?? "",
                        "country": data.whois['Abuse Country'] ?? "",
                        "email": data.whois['Abuse email'] ?? "",
                        "fax": data.whois['Abuse Fax'] ?? "",
                        "name": data.whois['Abuse Name'] ?? "",
                        "organization": data.whois['Abuse Organization'] ?? "",
                        "phone": data.whois['Abuse phone'] ?? "",

                        "name1": data.whois['Abuse'] ?? "",
                        "abuseEmail": data.whois['Abuse Abuse Contact Email'] ?? "",
                        "abusePhone": data.whois['Abuse Abuse Contact Phone'] ?? "",
                        "ianaId": data.whois['Abuse IANA ID'] ?? "",
                        "url": data.whois['Abuse URL'] ?? "",
                    }
                }
            ],
            status: [
                { name: "client transfer prohibited", enabled: data.whois['Client Transfer Prohibited'] ?? false },
                { name: "client update prohibited", enabled: data.whois['Client Update Prohibited'] ?? false },
                { name: "client delete prohibited", enabled: data.whois['Client Delete Prohibited'] ?? false },
            ],
            nameservers: data.whois['Name Server'] ?? [],
            secureDNS: data.whois['DNSSEC'] ?? {},
            domain: {
                ldhName: data.whois['Domain Name'] ?? "",
                handle: data.whois['Registry domain ID'] ?? "",
            },
            events: [
                { name: "registration", date: data.whois['Registry Registration Date'] ?? "" },
                { name: "expiration", date: data.whois['Registry Expiry Date'] ?? "" },
                { name: "last changed", date: data.whois['Registry Last Updated Date'] ?? "" },
                { name: "last RDAP database update", date: data.whois['>>> Last update of WHOIS database']?.slice(0, -3) ?? "" },
            ]
        };
    
    console.log(data)

    return true

}

</script>

<template>
    <main>
        <div class="page">
            <div class="page-head">
                <div>
                    <h1>Domain Lookup</h1>
                    <p class="desc">Who a domain is registered with: registrar, nameservers, status, dates and contacts.</p>
                </div>
            </div>
            <form class="search input-row" @submit.prevent="searchFunction">
                <input v-model="search" type="text" name="search" placeholder="ignore-me.com" aria-label="Domain" maxlength="2048">
                <button class="primary">Lookup</button>
            </form>
            <p v-if="react_error == 'TLD_NOT_FOUND'" class="error err-text">We can currently can not provide information for this TLD: {{ react_error }}</p>
            <p v-if="react_error == 'TLD_INVALID'" class="error err-text">Please enter a valid Domain: {{ react_error }}</p>
            <p v-if="react_error == 'TLD_NOT_REGISTERED'" class="error err-text">This TLD is not registered: {{ react_error }}</p>
            <div v-if="load && react_error == ''" class="loader">
                <span class="spinner" aria-label="Loading"></span>
            </div>
            <div id="object">
                <section v-if="tldInfo.domain.ldhName">
                        <h2>Domain information</h2>
                    <dl class="kv">
                            <dt>Name</dt>
                            <dd>{{ tldInfo.domain.ldhName }}</dd>

                            <dt>Registry domain ID</dt>
                            <dd>{{ tldInfo.domain.handle }}</dd>

                            <dt>Nameservers</dt>
                            <dd>
                                <ul>
                                    <li v-for="ns in tldInfo.nameservers" :key="ns.ldhName">
                                        {{ ns.ldhName }}
                                    </li>
                                </ul>
                            </dd>

                            <dt>Status</dt>
                            <dd>
                                <ul>
                                    <li
                                        v-for="status in tldInfo.status"
                                        :key="status.name"
                                        v-show="status.enabled"
                                    >
                                        {{ status.name }}
                                    </li>
                                </ul>
                            </dd>

                            <dt>Dates</dt>
                            <dd>
                                <div
                                    class="event"
                                    v-for="event in tldInfo.events"
                                    :key="event.name"
                                    v-show="event.date"
                                >
                                    <span class="event-name">{{ event.name }}</span>
                                    <span class="event-date">{{ event.date ?? "Not available" }}</span>
                                </div>
                            </dd>
                    </dl>
                </section>
                <section v-for="entitie in tldInfo.entities" :key="entitie.role"> 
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
                <section v-if="tldInfo.domain.ldhName"> 
                    <section> 
                            <h2>DNSSEC</h2>
                        <dl class="kv">
                                <dt>Delegation signed</dt>
                                <dd>{{ tldInfo.secureDNS.delegationSigned ?? "Not available" }}</dd>
                        </dl>
                    </section>
                </section>
            </div>
            <div id="object">
                <section v-if="tldWhoIS.domain.ldhName">
                        <h2>Domain information</h2>
                    <dl class="kv">
                            <dt>Name</dt>
                            <dd>{{ tldWhoIS.domain.ldhName }}</dd>

                            <dt>Registry domain ID</dt>
                            <dd>{{ tldWhoIS.domain.registrarIanaId }}</dd>

                            <dt>Nameservers</dt>
                            <dd>
                                <ul>
                                    <li v-for="ns in tldWhoIS.nameservers" :key="ns">
                                        {{ ns }}
                                    </li>
                                </ul>
                            </dd>

                        <!-- <div class="box">
                            <div class="label">Status</div>
                            <div class="value">
                                <ul>
                                    <li
                                        v-for="status in tldWhoIS.status"
                                        :key="status"
                                        v-show="status.enabled"
                                    >
                                        {{ status.name }}
                                    </li>
                                </ul>
                            </div>
                        </div> -->

                            <dt>Dates</dt>
                            <dd>
                                <div
                                    class="event"
                                    v-for="event in tldWhoIS.events"
                                    :key="event.name"
                                    v-show="event.date"
                                >
                                    <span class="event-name">{{ event.name }}</span>
                                    <span class="event-date">{{ event.date ?? "Not available" }}</span>
                                </div>
                            </dd>
                    </dl>
                </section>
                <section v-for="entitie in tldWhoIS.entities" :key="entitie"> 
                        <h2>{{ entitie.role }}</h2>
                    <dl class="kv">
                            <dt>Role name</dt>
                            <dd>{{ entitie.data?.name1 ?? "Not available" }}</dd>
                            <dt>Name</dt>
                            <dd>{{ entitie.data?.name ?? "Not available" }}</dd>
                            <dt>Organization</dt>
                            <dd>{{ entitie.data?.organization ?? "Not available" }}</dd>
                            <dt>Email</dt>
                            <dd>{{ entitie.data?.email ?? "Not available" }}</dd>
                            <dt>Phone</dt>
                            <dd>{{ entitie.data?.phone ?? "Not available" }}</dd>
                            <dt>Fax</dt>
                            <dd>{{ entitie.data?.fax ?? "Not available" }}</dd>
                            <dt>City</dt>
                            <dd>{{ entitie.data?.city ?? "Not available" }}</dd>    
                            <dt>PLZ</dt>
                            <dd>{{ entitie.data?.postalCode ?? "Not available" }}</dd>
                            <dt>State</dt>
                            <dd>{{ entitie.data?.state ?? "Not available" }}</dd>
                            <dt>Country</dt>
                            <dd>{{ entitie.data?.country ?? "Not available" }}</dd>
                            <dt>Abuse email</dt>
                            <dd>{{ entitie.data?.abuseEmail ?? "Not available" }}</dd>
                            <dt>Abuse phone</dt>
                            <dd>{{ entitie.data?.abusePhone ?? "Not available" }}</dd>
                            <dt>IANA ID</dt>
                            <dd>{{ entitie.data?.ianaId ?? "Not available" }}</dd>
                            <dt>URL</dt>
                            <dd>{{ entitie.data?.url ?? "Not available" }}</dd>
                            <dt>Handle</dt>
                            <dd>{{ entitie.data?.handle ?? "Not available" }}</dd>
                    </dl>
                </section>
                <section v-if="tldWhoIS.domain.ldhName"> 
                    <section> 
                            <h2>DNSSEC</h2>
                        <dl class="kv">
                                <dt>Delegation signed</dt>
                                <dd>{{ tldWhoIS.secureDNS ?? "Not available" }}</dd>
                        </dl>
                    </section>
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
