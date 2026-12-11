# 地图 Demo

最小前端 demo：只抽取 eim-webui 的 `LocationMap` 组件（`src/shared/diagram/LocationMap.tsx`、
`mapLabels.ts`、`diagram.css` 的 `.diagram-map*` 部分），去掉 React/antd 依赖，
改为原生 HTML/CSS/JS，行为保持一致：

- 非交互底图（OpenFreeMap liberty 样式），地名按中文优先本地化；
- 缩放按误差半径自动计算（显示半径约 56px，zoom 钳制在 1~16）；
- SVG 叠加误差圆与中心点，左下角比例尺；
- 署名展开显示，地图就绪 5 秒后自动收起为图标，可手动展开/收起；
- 加载中提示与 15 秒超时/加载失败的「地图无法使用」状态。

## 运行

需要能访问外网（底图瓦片与 MapLibre CDN）：

```sh
cd demo
python3 -m http.server 8000
# 浏览器打开 http://localhost:8000/
```

页面提供三个样例（`cell`/`site`/`area` 三种坐标来源，数值取自仓库测试夹具）
与自定义经纬度/误差半径输入。地图库版本与 eim-webui 一致（maplibre-gl 5.24.1，CDN 加载，
不进本仓依赖）。

## 组件接口

`createLocationMap(container, {lat, lon, rangeMeters, locale, onState})`（`map.js`）：
返回 `{zoom, metersPerPixel, scaleMeters, destroy()}`；`onState` 回调
`'loading' | 'ready' | 'unavailable'`，分别对应原组件的三种状态。
