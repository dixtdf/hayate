<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted, watch } from "vue";
import {
  Network,
  Router,
  Layers3,
  History,
  CalendarClock,
  Plus,
  ChevronRight,
  Activity,
  Search,
  Play,
  Settings2,
  X,
  RefreshCw,
  ArrowRight,
  Clock3,
  Check,
  Square,
  Wind,
  Server,
  Radio,
  Copy,
  ChartNoAxesCombined,
} from "lucide-vue-next";
import Topology from "./Map.vue";
import {
  type Device,
  type Snapshot,
  type NodeInfo,
  type Task,
  type Mode,
  api,
  clock,
  time,
  minute,
  modes,
  states,
  sources,
  fmt,
} from "./model";
const pages = [
  ["map", "网络总览", Network],
  ["devices", "客户端", Router],
  ["nodes", "测速节点", Layers3],
  ["plan", "自动编排", CalendarClock],
  ["reports", "测速记录", History],
] as const;
const page = ref("map"),
  modal = ref(""),
  notice = ref(""),
  fault = ref(""),
  busy = ref(false);
const state = ref<Snapshot>({
  now: 0,
  devices: [],
  last: {},
  active: [],
  version: "",
  parallel: 3,
});
const nodes = ref<NodeInfo[]>([]),
  history = ref<Task[]>([]),
  offset = ref(0),
  filterID = ref("");
const search = ref(""),
  area = ref(""),
  isp = ref(""),
  limit = ref(50);
const chosen = ref<Device>(),
  target = ref(""),
  mode = ref<Mode>("latency"),
  device = ref(""),
  detail = ref<Task>();
const all = computed(() => state.value.devices),
  online = computed(() =>
    all.value.filter((d) => state.value.now - d.seen <= 45),
  );
const daily = computed(() => all.value.filter((d) => d.daily));
const queue = computed(() => state.value.active);
const provinces = computed(() =>
  [...new Set(nodes.value.map((n) => n.province))].sort((a, b) =>
    a.localeCompare(b, "zh"),
  ),
);
const carriers = computed(() => [
  ...new Set(nodes.value.map((n) => n.carrier || "未标注")),
]);
const matches = computed(() =>
  nodes.value.filter(
    (n) =>
      (!area.value || area.value === n.province) &&
      (!isp.value || isp.value === (n.carrier || "未标注")) &&
      [n.city, n.name, n.id, n.carrier, n.province]
        .join(" ")
        .includes(search.value.trim()),
  ),
);
const names = computed(() => new Map(nodes.value.map((n) => [n.id, n.name])));
const lookup = (id: string) => all.value.find((d) => d.id === id);
const selected = computed(() => lookup(device.value));
let timer: number,
  toastTimer: number,
  serial = 0;
function flash(m: string) {
  notice.value = m;
  clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => (notice.value = ""), 3800);
}
async function refresh() {
  const ticket = ++serial;
  try {
    const [s, h, n] = await Promise.all([
      api<Snapshot>("state"),
      api<Task[]>(
        "history?offset=" +
          offset.value +
          "&device=" +
          encodeURIComponent(filterID.value),
      ),
      nodes.value.length ? null : api<NodeInfo[]>("nodes"),
    ]);
    if (ticket !== serial) return;
    state.value = s;
    history.value = h;
    if (n) nodes.value = n;
    fault.value = "";
  } catch {
    if (ticket === serial) fault.value = "无法连接控制中心，正在重试";
  }
}
onMounted(() => {
  refresh();
  timer = window.setInterval(refresh, 5000);
});
onUnmounted(() => {
  clearInterval(timer);
  clearTimeout(toastTimer);
});
watch([area, isp, search], () => (limit.value = 50));
watch([filterID, offset], refresh);
const start = ref("02:00"),
  end = ref("06:00"),
  parallel = ref(3),
  planIDs = ref<string[]>([]),
  planNode = ref(""),
  planMode = ref(""),
  preview = ref<Device[]>([]);
watch(
  [start, end, parallel, planIDs, planNode, planMode],
  () => (preview.value = []),
  { deep: true },
);
function go(view: string) {
  if (view === "join") {
    modal.value = view;
    return;
  }
  modal.value = "";
  page.value = view;
  offset.value = 0;
  filterID.value = "";
  if (view === "plan") {
    parallel.value = state.value.parallel;
    planIDs.value = all.value.map((d) => d.id);
    preview.value = [];
  }
  window.scrollTo(0, 0);
}
function edit(d: Device) {
  chosen.value = { ...d };
  modal.value = "edit";
}
function run(d?: Device, node?: string) {
  const a = d || online.value[0] || all.value[0];
  if (!a) {
    go("join");
    return;
  }
  device.value = a.id;
  target.value = node || a.node;
  mode.value = a.mode;
  modal.value = "run";
}
function report(t: Task) {
  detail.value = t;
  modal.value = "report";
}
async function act(f: () => Promise<void>) {
  if (busy.value) return;
  busy.value = true;
  try {
    await f();
    await refresh();
  } catch (e) {
    flash((e as Error).message);
  } finally {
    busy.value = false;
  }
}
function save() {
  act(async () => {
    await api("device", chosen.value);
    modal.value = "";
    flash("客户端设置已保存");
  });
}
function begin() {
  act(async () => {
    await api("run", {
      device: device.value,
      node: target.value,
      mode: mode.value,
    });
    modal.value = "";
    go("map");
    flash("已加入队列，等待客户端领取");
  });
}
function plan(apply: boolean) {
  act(async () => {
    const data = {
      start: minute(start.value),
      end: minute(end.value),
      parallel: parallel.value,
      ids: planIDs.value,
      node: planNode.value,
      mode: planMode.value,
      apply,
    };
    preview.value = await api<Device[]>("plan", data);
    if (apply) {
      flash("每日编排已应用");
      go("devices");
    }
  });
}
function stop(t: Task) {
  act(async () => {
    await api("cancel", { id: t.id });
    flash("已请求停止");
  });
}
const address =
  location.hostname === "localhost" || location.hostname === "127.0.0.1"
    ? "127.0.0.1:8585"
    : location.host;
const latest = computed(() =>
  page.value === "map" ? history.value.slice(0, 4) : history.value,
);
const menu = computed(() => pages.find((i) => i[0] === page.value)!);
const titles: Record<string, string> = {
  join: "接入 OpenWrt",
  edit: "客户端设置",
  report: "测速报告",
  run: "立即单测",
};
const stats = computed(() => [
  {
    icon: Router,
    title: "在线客户端",
    num: online.value.length,
    sub: "/ " + all.value.length,
    tone: "blue",
    page: "devices",
  },
  {
    icon: Layers3,
    title: "测速节点",
    num: nodes.value.length,
    sub: provinces.value.length + " 个地区",
    tone: "teal",
    page: "nodes",
  },
  {
    icon: CalendarClock,
    title: "每日计划",
    num: daily.value.length,
    sub: "台设备",
    tone: "purple",
    page: "plan",
  },
  {
    icon: Activity,
    title: "正在测试",
    num: queue.value.filter((t) => t.state === "running").length,
    sub: queue.value.filter((t) => t.state === "queued").length + " 项等待",
    tone: "orange",
    page: "map",
  },
]);
function updateTime(e: Event) {
  if (chosen.value) {
    chosen.value.minute = minute((e.target as HTMLInputElement).value);
    chosen.value.window = Math.min(
      chosen.value.window,
      1440 - chosen.value.minute,
    );
  }
}
async function copy() {
  try {
    await navigator.clipboard.writeText(address);
    flash("已复制服务地址");
  } catch {
    flash(address);
  }
}
</script>
<template>
  <aside>
    <div class="brand">
      <div><Wind /></div>
      Hayate
    </div>
    <div class="navlabel">工作区</div>
    <nav>
      <button
        v-for="[key, name, icon] in pages"
        :class="{ active: key === page }"
        @click="go(key)"
      >
        <component :is="icon" />{{ name
        }}<span v-if="key === 'devices' && all.length">{{ all.length }}</span>
      </button>
    </nav>
    <div class="sidefoot">
      <div><Server /> 控制中心</div>
      <small>{{ address }}</small>
      <div class="version">
        <i class="dot" :class="{ online: state.now && !fault }" />
        {{ fault ? "重连中" : state.now ? "服务在线" : "连接中" }}
        <small>v{{ state.version || "—" }}</small>
      </div>
    </div>
  </aside>
  <main>
    <header>
      <div class="crumb">
        <span>疾风测速</span><ChevronRight />{{ menu[1] }}
      </div>
      <div class="actions">
        <span class="time"
          ><Radio />
          {{
            state.now ? time(state.now).slice(-8) : "--:--:--"
          }}
          北京时间</span
        ><button class="square" title="刷新" @click="refresh">
          <RefreshCw /></button
        ><button class="primary" @click="go('join')"><Plus />接入客户端</button>
      </div>
    </header>
    <section>
      <div v-if="fault" class="warn">{{ fault }}</div>
      <div class="pagehead">
        <h1>{{ page === "map" ? "网络拓扑" : menu[1] }}</h1>
        <div class="actions" v-if="page === 'map' || page === 'devices'">
          <button @click="go('plan')"><CalendarClock />一键编排</button
          ><button @click="run()" :disabled="!all.length" class="primary">
            <Play />立即单测
          </button>
        </div>
        <span class="pill" v-if="page === 'nodes'"
          >内置快照 · {{ nodes.length }} 个节点</span
        >
      </div>
      <div v-if="page === 'map'" class="stats">
        <button v-for="s in stats" @click="go(s.page)">
          <div class="tile" :class="s.tone"><component :is="s.icon" /></div>
          <div>
            <small>{{ s.title }}</small
            ><strong>{{ s.num }}</strong
            ><span>{{ s.sub }}</span>
          </div>
        </button>
      </div>
      <Topology
        v-if="page === 'map'"
        :state="state"
        :count="nodes.length"
        :provinces="provinces.length"
        @open="edit"
        @go="go"
      />
      <div
        v-if="queue.length && ['map', 'devices', 'reports'].includes(page)"
        class="panel"
      >
        <div class="row">
          <h2>任务队列 · {{ queue.length }}</h2>
        </div>
        <div class="row item" v-for="t in queue">
          <b>{{ lookup(t.device)?.name }}</b
          ><span>{{ names.get(t.node) }} · {{ modes[t.mode] }}</span
          ><span class="pill">{{ states[t.state] }}</span
          ><button class="link" @click="stop(t)"><Square />停止</button>
        </div>
      </div>
      <div v-if="page === 'devices'" class="panel">
        <div v-if="!all.length" class="empty">
          <Router />还没有客户端<button @click="go('join')">
            查看接入方式
          </button>
        </div>
        <div v-for="d in all" class="row item">
          <div class="double">
            <b
              ><i class="dot" :class="{ online: online.includes(d) }" />{{
                d.name
              }}</b
            ><small
              >{{ d.group || "未分组" }} · {{ d.wan || "默认出口" }}</small
            >
          </div>
          <div class="double">
            {{ names.get(d.node)
            }}<small
              >{{ modes[d.mode] }} ·
              {{ d.daily ? "每天 " + clock(d.minute) : "未编排" }}</small
            >
          </div>
          <div class="double">
            {{ time(d.seen) }}<small>最后心跳 · v{{ d.version }}</small>
          </div>
          <div class="actions">
            <button @click="edit(d)"><Settings2 />设置</button
            ><button class="link" @click="run(d)"><Play />单测</button>
          </div>
        </div>
      </div>
      <div v-if="page === 'nodes'" class="panel">
        <div class="row filters">
          <label class="search"
            ><Search /><input
              placeholder="搜索名称、城市或 IP"
              v-model="search" /></label
          ><select v-model="area">
            <option value="">全部地区</option>
            <option v-for="p in provinces">{{ p }}</option></select
          ><select v-model="isp">
            <option value="">全部运营商</option>
            <option v-for="i in carriers">{{ i }}</option></select
          ><small>共 {{ matches.length }} 条</small>
        </div>
        <div class="scroll">
          <table>
            <thead>
              <tr>
                <th>节点名称</th>
                <th>省份 / 城市</th>
                <th>运营商</th>
                <th>节点地址</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="n in matches.slice(0, limit)" :key="n.id">
                <td>
                  <b>{{ n.name }}</b>
                </td>
                <td>{{ n.province }} / {{ n.city }}</td>
                <td>{{ n.carrier || "未标注" }}</td>
                <td>{{ n.id }}</td>
                <td>
                  <button class="link" @click="run(undefined, n.id)">
                    <Play />指定单测
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="empty" v-if="!matches.length">没有匹配节点</div>
        <button
          class="more"
          v-if="limit < matches.length"
          @click="limit += 100"
        >
          加载更多
        </button>
      </div>
      <div v-if="page === 'plan'" class="columns">
        <form class="panel form" @submit.prevent="plan(false)">
          <h2>每日测试窗口</h2>
          <small>北京时间 · 在同一天内均匀分配，离线设备可在窗口内补测。</small>
          <div class="pair">
            <label>开始时间<input v-model="start" type="time" required /></label
            ><label>结束时间<input v-model="end" type="time" required /></label>
          </div>
          <label
            >全局并发数<input
              type="number"
              min="1"
              max="12"
              v-model.number="parallel"
              required
          /></label>
          <label
            >测试模式<select v-model="planMode">
              <option value="">沿用客户端设置</option>
              <option v-for="(v, k) in modes" :value="k">{{ v }}</option>
            </select></label
          >
          <label
            >测速节点<select v-model="planNode">
              <option value="">沿用各自节点</option>
              <option v-for="n in nodes" :value="n.id">
                {{ n.name }} · {{ n.city }}
              </option>
            </select></label
          >
          <div class="hint">
            同一出口组、同一节点各允许一个任务运行。已执行的每日任务当天不会重复。
          </div>
          <div
            class="warn"
            v-if="
              planIDs.some(
                (id) =>
                  (planMode || lookup(id)?.mode) !== 'latency' &&
                  !lookup(id)?.bandwidth,
              )
            "
          >
            部分客户端尚未配置带宽会话，建议先选择 TCP 时延。
          </div>
          <button class="primary" :disabled="busy || !planIDs.length">
            <CalendarClock />预览编排
          </button>
        </form>
        <div class="panel">
          <div class="row">
            <h2>参与设备 · {{ planIDs.length }}</h2>
            <button
              class="link"
              @click="
                planIDs =
                  planIDs.length === all.length ? [] : all.map((d) => d.id)
              "
            >
              {{ planIDs.length === all.length ? "取消全选" : "全部选择" }}
            </button>
          </div>
          <label class="row item choice" v-for="d in all"
            ><input type="checkbox" v-model="planIDs" :value="d.id" /><b>{{
              d.name
            }}</b
            ><small>{{ d.group || "未分组" }}</small
            ><span class="pill" v-if="preview.find((v) => v.id === d.id)">{{
              clock(preview.find((v) => v.id === d.id)!.minute)
            }}</span></label
          >
          <div class="empty" v-if="!all.length">
            <CalendarClock />接入客户端后即可分配每日任务<button
              @click="go('join')"
            >
              接入客户端
            </button>
          </div>
          <div v-if="preview.length" class="row">
            <small>共 {{ preview.length }} 台，每日一次</small
            ><button class="primary" :disabled="busy" @click="plan(true)">
              <Check />确认应用
            </button>
          </div>
        </div>
      </div>
      <div class="panel" v-if="page === 'map' || page === 'reports'">
        <div class="row" v-if="page === 'map'">
          <h2>最近测速</h2>
          <button class="link" @click="go('reports')">
            全部记录<ArrowRight />
          </button>
        </div>
        <div v-else class="row filters">
          <select v-model="filterID" @change="offset = 0">
            <option value="">全部客户端</option>
            <option v-for="d in all" :value="d.id">{{ d.name }}</option></select
          ><small>最新记录优先 · 北京时间</small>
        </div>
        <div class="scroll" v-if="latest.length">
          <table>
            <thead>
              <tr>
                <th>客户端</th>
                <th>节点</th>
                <th>下载 / 上传 Mbps</th>
                <th>TCP 时延</th>
                <th>状态</th>
                <th>测试时间</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="t in latest"
                :key="t.id"
                @click="report(t)"
                class="clickable"
              >
                <td>{{ lookup(t.device)?.name }}</td>
                <td>{{ names.get(t.node) || t.node }}</td>
                <td>{{ fmt(t.down) }} / {{ fmt(t.up) }}</td>
                <td>{{ fmt(t.rtt) }} ms</td>
                <td>
                  <span
                    class="pill"
                    :class="t.state === 'done' ? 'teal' : 'orange'"
                    >{{ states[t.state] }}</span
                  >
                </td>
                <td>{{ time(t.finished) }}</td>
                <td><button class="link">详情</button></td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="empty" v-else>
          <ChartNoAxesCombined />{{ offset ? "没有更多记录" : "暂无测速记录" }}
        </div>
        <div class="row" v-if="page === 'reports'">
          <button @click="offset -= 100" :disabled="!offset">上一页</button
          ><small>第 {{ 1 + offset / 100 }} 页</small
          ><button @click="offset += 100" :disabled="latest.length < 100">
            下一页
          </button>
        </div>
      </div>
    </section>
  </main>
  <div class="shade" v-if="modal" @click.self="modal = ''">
    <div
      class="dialog"
      role="dialog"
      aria-modal="true"
      :aria-label="titles[modal]"
    >
      <div class="row">
        <h2>{{ titles[modal] }}</h2>
        <button class="square" @click="modal = ''" title="关闭"><X /></button>
      </div>
      <div v-if="modal === 'join'" class="form">
        <div class="hint">
          在 OpenWrt 上安装 hayate-agent 和 luci-app-hayate，打开「服务 → Hayate
          网络测速」。
        </div>
        <label
          >控制中心地址
          <div class="row address">
            <b>{{ address }}</b
            ><button @click="copy" title="复制地址"><Copy /></button></div
        ></label>
        <p>
          填入 IP
          和端口，启用服务并保存。设备会自动注册，随后可在「自动编排」分配每日测试。
        </p>
        <small>无需配对码。仅在可信内网中开放管理端口。</small>
        <button class="primary" @click="go('devices')">
          查看客户端<ChevronRight />
        </button>
      </div>
      <form
        v-if="modal === 'edit' && chosen"
        class="form"
        @submit.prevent="save"
      >
        <small
          >{{ chosen.id }} · v{{ chosen.version }} ·
          {{ chosen.wan || "默认出口" }}</small
        >
        <div class="pair">
          <label
            >客户端名称<input
              required
              v-model="chosen.name"
              maxlength="48" /></label
          ><label
            >出口组<input
              v-model="chosen.group"
              placeholder="留空表示独立出口"
              maxlength="48"
          /></label>
        </div>
        <label
          >默认测速节点<select v-model="chosen.node">
            <option v-for="n in nodes" :value="n.id">
              {{ n.name }} · {{ n.id }}
            </option>
          </select></label
        >
        <label
          >模式<select v-model="chosen.mode">
            <option v-for="(v, k) in modes" :value="k">{{ v }}</option>
          </select></label
        >
        <label class="choice"
          ><input type="checkbox" v-model="chosen.daily" />启用每日测速</label
        >
        <div class="pair" v-if="chosen.daily">
          <label
            >北京时间<input
              required
              type="time"
              :value="clock(chosen.minute)"
              @change="updateTime" /></label
          ><label
            >补测窗口（分钟）<input
              required
              type="number"
              min="1"
              :max="1440 - chosen.minute"
              v-model.number="chosen.window"
          /></label>
        </div>
        <div class="warn" v-if="!chosen.bandwidth && chosen.mode !== 'latency'">
          尚未配置本地测速会话提供器，无法测量上下行。
        </div>
        <div class="actions">
          <button type="button" @click="run(chosen)"><Play />单测</button
          ><button
            type="button"
            @click="
              go('reports');
              filterID = chosen.id;
            "
          >
            <Clock3 />历史</button
          ><button class="primary" :disabled="busy">保存</button>
        </div>
      </form>
      <form class="form" v-if="modal === 'run'" @submit.prevent="begin">
        <label
          >客户端<select v-model="device" required>
            <option v-for="d in all" :value="d.id">
              {{ d.name }} · {{ online.includes(d) ? "在线" : "离线" }}
            </option>
          </select></label
        >
        <label
          >测速节点<select v-model="target" required>
            <option v-for="n in nodes" :value="n.id">
              {{ n.name }} · {{ n.id }}
            </option>
          </select></label
        >
        <label
          >测试模式<select v-model="mode">
            <option v-for="(v, k) in modes" :value="k">{{ v }}</option>
          </select></label
        >
        <small>手动任务优先排队，10 分钟内未被领取会自动过期。</small>
        <div class="warn" v-if="mode !== 'latency'">
          {{
            selected?.bandwidth
              ? "带宽测试将消耗流量，请留意出口负载。"
              : "该客户端尚未配置测速会话，只能测量 TCP 时延。"
          }}
        </div>
        <button
          class="primary"
          :disabled="busy || (!selected?.bandwidth && mode !== 'latency')"
        >
          <Play />开始测试
        </button>
      </form>
      <div v-if="modal === 'report' && detail" class="form">
        <h3>
          {{ lookup(detail.device)?.name }} · {{ names.get(detail.node) }}
        </h3>
        <small
          >{{ time(detail.started || detail.created) }} ·
          {{ sources[detail.source] }} · {{ modes[detail.mode] }} ·
          {{ states[detail.state] }}</small
        >
        <div class="pair numbers">
          <div>
            下载 Mbps<strong>{{ fmt(detail.down) }}</strong>
          </div>
          <div>
            上传 Mbps<strong>{{ fmt(detail.up) }}</strong>
          </div>
          <div>
            TCP 时延 ms<strong>{{ fmt(detail.rtt) }}</strong>
          </div>
          <div>
            抖动 ms<strong>{{ fmt(detail.jitter) }}</strong>
          </div>
        </div>
        <div>
          建连失败率
          {{ fmt(detail.loss ?? (detail.rtt ? 0 : undefined)) }}%　流量
          {{ fmt((detail.bytes || 0) / 1048576) }} MiB
        </div>
        <div v-if="detail.error" class="warn">{{ detail.error }}</div>
        <small>{{ detail.node }} · {{ detail.id }}</small>
        <button
          class="primary"
          @click="
            run(lookup(detail.device), detail.node);
            mode = detail.mode;
          "
        >
          再次测试
        </button>
      </div>
    </div>
  </div>
  <div class="toast" v-if="notice" role="status">{{ notice }}</div>
</template>
