// Hash routes shared by the static demo and the VitePress landing page.
export const demoScenes = {
  overview: { label: '服务器总览', hint: '切换卡片与列表，试试收藏和分组', path: '/' },
  search: { label: '全局搜索', hint: '对比 nginx 容器和同名系统服务', path: '/?demoSearch=nginx' },
  docker: { label: '异常容器', hint: '选取 billing-worker 日志，准备 AI 草稿', path: '/hosts/host-sg-app-01?tab=docker&focus=ctr-sg-billing-worker' },
  disk: { label: '磁盘告警', hint: '定位使用率 88.4% 的 /data 挂载点', path: '/hosts/host-sg-app-01?tab=disks&focus=disk-sg-data' },
  services: { label: '跨机服务', hint: '查看 Core API 在两台主机上的部署', path: '/services?focus=svc-core-api' },
  dns: { label: '域名解析', hint: '查看 ops-demo.dev 的 DNS 记录', path: '/domains?focus=dom-ops-demo' },
  certificates: { label: '自动证书', hint: '查看签发失败与待补发目标', path: '/certificates?tab=managed&filter=attention' },
  ssh: { label: '模拟 Web SSH', hint: '连接演示终端，试试手机快捷键', path: '/hosts/host-hk-edge-01?tab=terminal' },
} as const
