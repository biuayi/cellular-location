// 地图小组件: 从 eim-webui 的 LocationMap 抽取的最小实现(去 React/antd, 保留行为).
// 非交互地图: 按误差半径定缩放, SVG 叠加误差圆与中心点, 比例尺, 署名自动收起.
'use strict';

const STYLE_URL = 'https://tiles.openfreemap.org/styles/liberty';
const RANGE_PIXELS = 56;
const MAP_TIMEOUT_MS = 15000;
const ATTRIBUTION_SHOWN_MS = 5000;
const METERS_PER_PIXEL_AT_ZOOM0 = 78271.51696;

// 地名按界面语言取, 缺该语言时退回当地名称(同源); 这里固定中文
const NAME_FIELDS = {
  'en': ['name:en', 'name_en'],
  'zh-CN': ['name:zh-Hans', 'name:zh'],
  'zh-HK': ['name:zh-Hant', 'name:zh'],
};

function localizeLabels(style, locale) {
  const label = ['coalesce', ...(NAME_FIELDS[locale] ?? []).map((field) => ['get', field]), ['get', 'name']];
  return {
    ...style,
    layers: style.layers.map((layer) => {
      if (layer.type !== 'symbol' || !JSON.stringify(layer.layout?.['text-field'] ?? '').includes('name')) return layer;
      return { ...layer, layout: { ...layer.layout, 'text-field': label } };
    }),
  };
}

function niceDistance(maxMeters) {
  const power = 10 ** Math.floor(Math.log10(maxMeters));
  return [5, 2, 1].map((step) => step * power).find((value) => value <= maxMeters) ?? power;
}

/**
 * 在 container 内画一幅非交互地图.
 * @param {HTMLElement} container 地图容器(需由 .diagram-map-canvas 占位尺寸)
 * @param {{lat:number, lon:number, rangeMeters:number, locale?:string,
 *          onState?:(state:'loading'|'ready'|'unavailable')=>void}} opts
 * @returns {{zoom:number, metersPerPixel:number, scaleMeters:number, destroy:()=>void}}
 */
function createLocationMap(container, opts) {
  const { lat, lon, rangeMeters, locale = 'zh-CN', onState } = opts;
  const groundAtZoom0 = METERS_PER_PIXEL_AT_ZOOM0 * Math.cos((lat * Math.PI) / 180);
  const zoom = Math.min(16, Math.max(1, Math.log2((groundAtZoom0 * RANGE_PIXELS) / Math.max(rangeMeters, 1))));
  const metersPerPixel = groundAtZoom0 / 2 ** zoom;
  const scaleMeters = niceDistance(metersPerPixel * 96);

  let map;
  let done = false;
  const settle = (next) => {
    if (done) return;
    done = true;
    window.clearTimeout(timer);
    if (next === 'unavailable') {
      map?.remove();
      map = undefined;
    }
    onState?.(next);
  };
  const timer = window.setTimeout(() => settle('unavailable'), MAP_TIMEOUT_MS);
  onState?.('loading');

  new Promise((resolve, reject) => {
    if (!window.maplibregl) return reject(new Error('maplibre-gl not loaded'));
    resolve(window.maplibregl);
  }).then(({ Map }) => {
    if (done || !container.isConnected) return;
    map = new Map({ attributionControl: false, center: [lon, lat], container, interactive: false, zoom });
    map.once('idle', () => settle('ready'));
    map.on('error', () => settle('unavailable'));
    map.setStyle(STYLE_URL, { transformStyle: (_previous, next) => localizeLabels(next, locale) });
  }).catch(() => settle('unavailable'));

  return {
    zoom,
    metersPerPixel,
    scaleMeters,
    destroy() {
      done = true;
      window.clearTimeout(timer);
      map?.remove();
    },
  };
}
