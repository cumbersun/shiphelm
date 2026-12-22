export const WEBPRO_SDK_URL =
  '/cdn/fe/static/libs/webpro.js?aid=0&globalName=apmPlus'

/**
 * Keep the WebPro console-provided precollect bootstrap minified and unchanged,
 * except for replacing its public SDK base URL with the internal CDN base URL.
 */
export const WEBPRO_PRECOLLECT_LOADER =
  '(function(n,e,r,t,a,o,s,i,c,l,f,m,p,u){o="precollect";s="getAttribute";i="addEventListener";c="PerformanceObserver";l=function(e){f=[].slice.call(arguments);f.push(Date.now(),location.href);(e==o?l.p.a:l.q).push(f)};l.q=[];l.p={a:[]};n[a]=l;m=document.createElement("script");m.src=r+"?aid="+t+"&globalName="+a;m.crossOrigin="anonymous";e.getElementsByTagName("head")[0].appendChild(m);if(i in n){l.pcErr=function(e){e=e||n.event;p=e.target||e.srcElement;if(p instanceof Element||p instanceof HTMLElement){n[a](o,"st",{tagName:p.tagName,url:p[s]("href")||p[s]("src")})}else{n[a](o,"err",e.error||e.message)}};l.pcRej=function(e){e=e||n.event;n[a](o,"reject",e.reason||e.detail&&e.detail.reason)};n[i]("error",l.pcErr,true);n[i]("unhandledrejection",l.pcRej,true)}if("PerformanceLongTaskTiming" in n){u=l.pp={entries:[]};u.observer=new PerformanceObserver(function(e){u.entries=u.entries.concat(e.getEntries())});u.observer.observe({entryTypes:["longtask","largest-contentful-paint","layout-shift"]})}})(window,document,"/cdn/fe/static/libs/webpro.js",0,"apmPlus");'

export const WEBPRO_AID = 1003202
export const WEBPRO_TOKEN = 'c0e605bb1480468aa53a042739409255'
export const WEBPRO_AUTH_FALLBACK_MS = 5_000
/** 仅生产构建注入独立于业务包的早期监控脚本。 */
export function createWebProBootstrapScript(env?: string): string {
  if (env !== 'prod' && env !== 'production') return '';
  const safeEnv = JSON.stringify('production');
  const token = JSON.stringify(WEBPRO_TOKEN);
  return `(function (w) {
  if (w.__codriveWebPro) return;

${WEBPRO_PRECOLLECT_LOADER}
(function (w) {
  var GLOBAL_NAME = 'apmPlus';
  var BRIDGE_NAME = '__codriveWebPro';
  var FALLBACK_MS = ${WEBPRO_AUTH_FALLBACK_MS};

  var started = false;
  var currentUserId = null;

  function normalizeUserId(userId) {
    if (userId === undefined || userId === null) return null;
    var normalized = String(userId).trim();
    return normalized && normalized !== '0' ? normalized : null;
  }

  function start(userId) {
    var verifiedUserId = normalizeUserId(userId);
    if (started) return;

    var config = {
      aid: ${WEBPRO_AID},
      token: ${token},
      env: ${safeEnv},
      plugins: {
        pageview: { routeMode: 'history' },
        resource: false,
        blankScreen: true
      }
    };
    if (verifiedUserId) config.userId = verifiedUserId;
    w[GLOBAL_NAME]('init', config);
    w[GLOBAL_NAME]('start');
    started = true;
    currentUserId = verifiedUserId;
    w.clearTimeout(fallbackTimer);
  }

  function syncUser(userId) {
    var verifiedUserId = normalizeUserId(userId);
    if (!started) {
      start(verifiedUserId);
      return;
    }
    if (currentUserId === verifiedUserId) return;
    if (!verifiedUserId) {
      w[GLOBAL_NAME]('config', { userId: 'anonymous-' + w.crypto.randomUUID() });
      currentUserId = null;
      return;
    }
    w[GLOBAL_NAME]('config', { userId: verifiedUserId });
    currentUserId = verifiedUserId;
  }

  w[BRIDGE_NAME] = {
    syncUser: syncUser
  };

  var fallbackTimer = w.setTimeout(function () { start(); }, FALLBACK_MS);
})(window);
})(window);`
}
