<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted, watch, nextTick } from "vue";
import {
  Router,
  Plus,
  Minus,
  Maximize,
  Network,
  Layers3,
  CalendarClock,
  ChevronRight,
  Server,
  Activity,
  Expand,
  Shrink,
} from "lucide-vue-next";
import { type Device, type Snapshot, fmt, clock, states } from "./model";
const props = defineProps<{
  state: Snapshot;
  count: number;
  provinces: number;
}>();
const emit = defineEmits<{ open: [d: Device]; go: [page: string] }>();
const frame = ref<HTMLDivElement>(),
  width = ref(1024),
  height = ref(500),
  full = ref(false);
const scale = ref(1),
  x = ref(0),
  y = ref(0),
  fold = ref(new Set<string>());
const groups = computed(() => {
  const m = new Map<string, Device[]>();
  for (const d of props.state.devices) {
    const k = d.group || "未分组";
    if (!m.has(k)) m.set(k, []);
    m.get(k)!.push(d);
  }
  let top = 0;
  return [...m].map(([label, ds]) => {
    const open = !fold.value.has(label),
      n = open ? ds.length : 1;
    const g = { label, ds, open, mid: top + (n - 1) * 52, top };
    top += n * 104 + 16;
    return g;
  });
});
const maxY = computed(() => {
  const last = groups.value.at(-1);
  return last ? last.mid * 2 - last.top : 0;
});
const center = computed(() => maxY.value / 2);
const empty = computed(() => !props.state.devices.length);
function fit() {
  const w = empty.value ? 846 : 900;
  const h = empty.value ? 310 : maxY.value + 150;
  if (width.value < 680) {
    scale.value = Math.min(1, (width.value - 12) / 345);
    x.value = (width.value - 330 * scale.value) / 2;
    y.value = 60;
    return;
  }
  scale.value = Math.min(
    1.12,
    (width.value - 24) / w,
    Math.max(0.61, (height.value - 30) / h),
  );
  scale.value = Math.max(0.35, scale.value);
  x.value = width.value / 2 - (w * scale.value) / 2;
  y.value = height.value / 2 - center.value * scale.value;
  if (!empty.value && y.value < 54) y.value = 65;
}
function zoom(d: number, cx = width.value / 2, cy = height.value / 2) {
  const z = Math.min(2, Math.max(0.32, scale.value * d));
  x.value = cx - ((cx - x.value) * z) / scale.value;
  y.value = cy - ((cy - y.value) * z) / scale.value;
  scale.value = z;
}
function wheel(e: WheelEvent) {
  const r = frame.value!.getBoundingClientRect();
  zoom(e.deltaY > 0 ? 0.9 : 1.1, e.clientX - r.left, e.clientY - r.top);
}
let prev: { x: number; y: number } | undefined;
function start(e: PointerEvent) {
  if ((e.target as HTMLElement).closest("button")) return;
  frame.value!.setPointerCapture(e.pointerId);
  prev = { x: e.clientX, y: e.clientY };
}
function move(e: PointerEvent) {
  if (!prev) return;
  x.value += e.clientX - prev.x;
  y.value += e.clientY - prev.y;
  prev = { x: e.clientX, y: e.clientY };
}
function toggle(label: string) {
  if (fold.value.has(label)) fold.value.delete(label);
  else fold.value.add(label);
}
let ro: ResizeObserver;
onMounted(() => {
  ro = new ResizeObserver(([r]) => {
    width.value = r.contentRect.width;
    height.value = r.contentRect.height;
    fit();
  });
  ro.observe(frame.value!);
});
onUnmounted(() => ro.disconnect());
watch(
  () => groups.value.map((g) => g.label + g.ds.length + g.open).join("|"),
  () => nextTick(fit),
);
function link(x1: number, y1: number, x2: number, y2: number) {
  const mid = (x1 + x2) / 2;
  return (
    "M" +
    x1 +
    " " +
    y1 +
    " C" +
    mid +
    " " +
    y1 +
    " " +
    mid +
    " " +
    y2 +
    " " +
    x2 +
    " " +
    y2
  );
}
const current = (d: Device) =>
  props.state.active.find((a) => a.device === d.id);
</script>
<template>
  <div
    ref="frame"
    class="map"
    :class="{ full }"
    @wheel.prevent="wheel"
    @pointerdown="start"
    @pointermove="move"
    @lostpointercapture="prev = undefined"
    @pointercancel="prev = undefined"
    @pointerup="prev = undefined"
  >
    <div class="legend">
      <span><i class="dot online" />在线</span
      ><span><i class="dot testing" />测试中</span
      ><span><i class="dot" />离线</span>
    </div>
    <button class="expand square" title="全屏切换" @click="full = !full">
      <Shrink v-if="full" /><Expand v-else />
    </button>
    <div
      class="board"
      :class="{ narrow: width < 680 }"
      :style="{
        transform: 'translate(' + x + 'px,' + y + 'px) scale(' + scale + ')',
      }"
    >
      <svg width="1" height="1" class="links" aria-hidden="true">
        <g v-if="empty">
          <path d="M225 0H323" />
          <path d="M522 0 C585 0 572 -77 615 -77" />
          <path d="M522 0 C585 0 572 77 615 77" />
          <circle
            v-for="p in [
              [226, 0],
              [323, 0],
              [522, 0],
              [615, -77],
              [615, 77],
            ]"
            :cx="p[0]"
            :cy="p[1]"
            r="4"
          />
        </g>
        <g v-for="g in groups" :key="g.label">
          <path :d="link(205, center, 320, g.mid)" />
          <template v-if="g.open">
            <path
              v-for="(d, i) in g.ds"
              :class="{ flow: current(d)?.state === 'running' }"
              :d="link(505, g.mid, 615, g.top + 104 * i)"
            />
          </template>
        </g>
      </svg>
      <div
        class="mapnode core"
        :style="{ left: empty ? '323px' : '5px', top: center + 'px' }"
      >
        <div class="coreicon"><Server /></div>
        <div>
          <strong>Hayate</strong
          ><small>控制中心 · {{ state.devices.length }} 台</small>
        </div>
      </div>
      <template v-if="empty">
        <button class="mapnode addnode" @click="emit('go', 'join')">
          <div class="tile blue"><Router /></div>
          <div>
            <strong>接入 OpenWrt</strong><small>添加第一台客户端</small>
          </div>
          <Plus />
        </button>
        <button class="mapnode first" @click="emit('go', 'nodes')">
          <div class="tile teal"><Layers3 /></div>
          <div>
            <strong>全球网测节点</strong
            ><small>{{ count }} 个节点 · {{ provinces }} 个地区</small>
          </div>
          <ChevronRight />
        </button>
        <button class="mapnode second" @click="emit('go', 'plan')">
          <div class="tile purple"><CalendarClock /></div>
          <div><strong>每日编排</strong><small>配置时间与并发数</small></div>
          <ChevronRight />
        </button>
      </template>
      <template v-for="g in groups" :key="g.label">
        <button
          class="mapnode groupnode"
          :style="{ top: g.mid + 'px' }"
          @click="toggle(g.label)"
        >
          <Network /><strong>{{ g.label }}</strong
          ><span>{{ g.ds.length }}</span
          ><component :is="g.open ? Minus : Plus" />
        </button>
        <template v-if="g.open"
          ><button
            v-for="(d, i) in g.ds"
            class="mapnode devnode"
            :style="{ top: g.top + 104 * i + 'px' }"
            @click="emit('open', d)"
          >
            <div class="deviceTitle">
              <i
                class="dot"
                :class="
                  state.now - d.seen > 45
                    ? ''
                    : current(d)?.state === 'running'
                      ? 'testing'
                      : 'online'
                "
              /><strong>{{ d.name }}</strong
              ><small>{{
                current(d)
                  ? states[current(d)!.state]
                  : d.daily
                    ? clock(d.minute)
                    : "手动"
              }}</small>
            </div>
            <div v-if="state.last[d.id]" class="metrics">
              ↓ {{ fmt(state.last[d.id].down) }}　 ↑
              {{ fmt(state.last[d.id].up) }}　
              {{ fmt(state.last[d.id].rtt) }} ms
            </div>
            <small v-else
              ><Activity /> {{ d.wan || "默认出口" }} · 暂无报告</small
            >
          </button></template
        >
      </template>
    </div>
    <div class="mapbar">
      <button title="缩小" @click="zoom(0.85)"><Minus /></button
      >{{ Math.round(scale * 100) }}%<button title="放大" @click="zoom(1.18)">
        <Plus /></button
      ><button title="适应窗口" @click="fit"><Maximize /></button>
    </div>
  </div>
</template>
