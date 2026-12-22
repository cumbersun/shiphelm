package monitor

const dashboardHTML = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>Event Consumer Monitor</title>
  <style>
    :root{color-scheme:dark;--bg:#0b1020;--panel:#121a2d;--line:#26324a;--text:#e7ecf5;--muted:#91a0b8;--blue:#68a7ff;--green:#45d39a;--amber:#f4bf62;--red:#ff7185}
    *{box-sizing:border-box}body{margin:0;background:radial-gradient(circle at top left,#14213b 0,#0b1020 42%);color:var(--text);font:14px/1.5 ui-sans-serif,system-ui,-apple-system,"Segoe UI",sans-serif;min-height:100vh}
    main{max-width:1440px;margin:auto;padding:28px}header{display:flex;justify-content:space-between;gap:20px;margin-bottom:22px}h1{font-size:26px;margin:0 0 5px}h2{font-size:15px;margin:0}.muted{color:var(--muted)}
    .live{display:flex;align-items:center;gap:8px;color:var(--green)}.dot{width:8px;height:8px;border-radius:50%;background:currentColor;box-shadow:0 0 14px currentColor}
    .cards{display:grid;grid-template-columns:repeat(5,minmax(150px,1fr));gap:12px;margin-bottom:16px}.card,.panel{background:rgba(18,26,45,.92);border:1px solid var(--line);border-radius:14px;box-shadow:0 16px 45px rgba(0,0,0,.16)}
    .card{padding:16px 18px}.label{color:var(--muted);font-size:12px;margin-bottom:5px}.value{font-size:27px;font-weight:700;font-variant-numeric:tabular-nums}.pending .value{color:var(--amber)}.dispatched .value{color:var(--green)}.failed .value{color:var(--red)}
    .grid{display:grid;grid-template-columns:1.3fr .7fr;gap:16px}.panel{padding:17px;overflow:hidden}.wide{grid-column:1/-1}.panel-head{display:flex;align-items:center;justify-content:space-between;gap:12px;margin-bottom:12px}
    table{width:100%;border-collapse:collapse}th{color:var(--muted);font-size:11px;text-align:left;text-transform:uppercase;letter-spacing:.04em;padding:9px 10px;border-bottom:1px solid var(--line)}td{padding:10px;border-bottom:1px solid rgba(38,50,74,.65);vertical-align:top}tbody tr:last-child td{border-bottom:0}tbody tr:hover{background:rgba(104,167,255,.045)}
    .mono{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px}.badge{display:inline-flex;border-radius:999px;padding:2px 8px;font-size:11px;border:1px solid currentColor}.badge.pending{color:var(--amber)}.badge.dispatched{color:var(--green)}.badge.failed{color:var(--red)}
    .bar{height:6px;border-radius:6px;background:#202a3e;overflow:hidden;margin-top:6px;width:120px}.bar>i{display:block;height:100%;background:var(--blue)}.error{color:var(--red);max-width:460px;overflow-wrap:anywhere}.empty{padding:28px;text-align:center;color:var(--muted)}
    #banner{display:none;padding:10px 13px;border:1px solid var(--red);color:var(--red);border-radius:10px;margin-bottom:14px}.target{overflow-wrap:anywhere}
    @media(max-width:960px){.cards{grid-template-columns:repeat(2,1fr)}.grid{grid-template-columns:1fr}.wide{grid-column:auto}main{padding:18px}}
  </style>
</head>
<body><main>
  <header><div><h1>Event Consumer</h1><div class="muted">事件消费与 Nexus 投递监控</div></div><div class="live"><span class="dot"></span><span id="liveText">正在连接</span></div></header>
  <div id="banner"></div>
  <section class="cards">
    <div class="card"><div class="label">输入事件</div><div class="value" id="inputTotal">—</div></div>
    <div class="card pending"><div class="label">等待投递</div><div class="value" id="pending">—</div></div>
    <div class="card dispatched"><div class="label">投递成功</div><div class="value" id="dispatched">—</div></div>
    <div class="card failed"><div class="label">投递失败</div><div class="value" id="failed">—</div></div>
    <div class="card"><div class="label">转换重试</div><div class="value" id="retryQueue">—</div></div>
  </section>
  <section class="grid">
    <div class="panel wide"><div class="panel-head"><h2>最近事件</h2><span class="muted" id="environment"></span></div><div style="overflow:auto"><table>
      <thead><tr><th>时间</th><th>来源请求</th><th>事件</th><th>资源</th><th>状态</th><th>重试</th><th>错误</th></tr></thead><tbody id="events"></tbody>
    </table></div></div>
    <div class="panel"><div class="panel-head"><h2>资源消费水位</h2><span class="muted">积压按输入 ID 估算</span></div><div style="overflow:auto;max-height:440px"><table>
      <thead><tr><th>资源</th><th>水位</th><th>积压</th></tr></thead><tbody id="offsets"></tbody>
    </table></div></div>
    <div class="panel"><div class="panel-head"><h2>转换重试队列</h2><span class="muted" id="refreshAt"></span></div><div style="overflow:auto;max-height:440px"><table>
      <thead><tr><th>请求</th><th>次数</th><th>错误</th></tr></thead><tbody id="retries"></tbody>
    </table></div></div>
    <div class="panel wide"><div class="panel-head"><h2>运行配置</h2></div><div class="muted">环境：<span id="envDetail"></span>　Dispatcher：<span id="dispatcherState"></span>　投递地址：<span class="mono target" id="webhook"></span>　启动时间：<span id="startedAt"></span></div></div>
  </section>
</main><script>
  const $=id=>document.getElementById(id);
  const esc=value=>String(value??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  const time=value=>value?new Date(value).toLocaleString('zh-CN',{hour12:false}):'—';
  const empty=(cols,text)=>'<tr><td colspan="'+cols+'" class="empty">'+text+'</td></tr>';
  async function refresh(){
    try{
      const response=await fetch('/internal/v1/monitor/summary',{cache:'no-store'});
      if(!response.ok)throw new Error(await response.text());
      const data=await response.json();
      $('banner').style.display='none';$('liveText').textContent='运行中 · 3 秒刷新';
      $('inputTotal').textContent=data.input.total;$('pending').textContent=data.outbox.pending||0;$('dispatched').textContent=data.outbox.dispatched||0;$('failed').textContent=data.outbox.failed||0;$('retryQueue').textContent=data.retryQueue;
      $('environment').textContent='环境 '+data.environment+' · 最新输入 ID '+data.input.latestId;$('envDetail').textContent=data.environment;$('dispatcherState').textContent=data.dispatcherEnabled?'已开启':'已关闭（只生成事件）';$('webhook').textContent=data.webhookUrl;$('startedAt').textContent=time(data.startedAt);$('refreshAt').textContent='更新于 '+time(data.serverTime);
      $('events').innerHTML=data.recentEvents.length?data.recentEvents.map(e=>'<tr><td>'+time(e.createdAt)+'</td><td class="mono">'+(e.requestEventId?'#'+e.requestEventId:'Backfill')+'</td><td><div>'+esc(e.eventType)+'</div><div class="mono muted">'+esc(e.eventId)+'</div></td><td><div>'+esc(e.aggregateType)+'</div><div class="mono muted">'+esc(e.aggregateId)+'</div></td><td><span class="badge '+esc(e.status)+'">'+esc(e.status)+'</span></td><td>'+e.retryCount+'</td><td class="error">'+esc(e.lastError||'')+'</td></tr>').join(''):empty(7,'暂无事件');
      $('offsets').innerHTML=data.offsets.length?data.offsets.map(o=>{const pct=data.input.latestId?Math.min(100,Math.round(o.offsetId/data.input.latestId*100)):100;return '<tr><td>'+esc(o.resource)+'</td><td><span class="mono">'+o.offsetId+'</span><div class="bar"><i style="width:'+pct+'%"></i></div></td><td>'+o.backlog+'</td></tr>'}).join(''):empty(3,'暂无水位');
      $('retries').innerHTML=data.recentRetries.length?data.recentRetries.map(item=>'<tr><td><div>'+esc(item.method)+' '+esc(item.path)+'</div><div class="mono muted">#'+item.requestEventId+'</div></td><td>'+item.retryCount+' / '+item.maxRetries+'</td><td class="error">'+esc(item.error)+'</td></tr>').join(''):empty(3,'当前没有转换重试');
    }catch(error){$('liveText').textContent='连接异常';$('banner').textContent=error.message;$('banner').style.display='block'}
  }
  refresh();setInterval(refresh,3000);
</script></body></html>`
