(function () {
  "use strict";

  var api = window.ModelFuseAPI;
  var isWails = !!(window._wails || location.hostname === "wails.localhost" || location.protocol === "wails:" || /wails/i.test(navigator.userAgent || ""));
  var windowRuntime = isWails ? import("/wails/runtime.js").catch(function () { return null; }) : Promise.resolve(null);
  var root = document.getElementById("app");
  var isPanelMode = new URLSearchParams(location.search).get("mode") === "panel";
  if (isPanelMode) document.body.classList.add("panel-mode");
  if (/^Win/.test(navigator.platform)) document.documentElement.classList.add("native-titlebar");

  var savedTheme = "";
  try { savedTheme = localStorage.getItem("modelfuse-theme") || ""; } catch (_) {}
  if (savedTheme === "dark") document.documentElement.setAttribute("data-theme", "dark");

  function navSvg(path) {
    return '<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">' + path + '</svg>';
  }

  var NAV = [
    { id: "overview", label: "总览", icon: navSvg('<rect x="2" y="2" width="5" height="5" rx="1"/><rect x="9" y="2" width="5" height="5" rx="1"/><rect x="2" y="9" width="5" height="5" rx="1"/><rect x="9" y="9" width="5" height="5" rx="1"/>') },
    { id: "agents", label: "Agent 接入", icon: navSvg('<rect x="2.5" y="3" width="11" height="8.5" rx="1.5"/><path d="M5.5 13.5h5M6 7l1.5 1.2L6 9.5M8.8 9.5h1.8"/>') },
    { id: "providers", label: "模型服务", icon: navSvg('<ellipse cx="8" cy="4" rx="5" ry="1.8"/><path d="M3 4v8c0 1 2.2 1.8 5 1.8s5-.8 5-1.8V4"/><path d="M3 8c0 1 2.2 1.8 5 1.8s5-.8 5-1.8"/>') },
    { id: "routing", label: "路由策略", icon: navSvg('<path d="M2.5 5h7.5M7.5 2.5L10 5 7.5 7.5M13.5 11H6M8.5 8.5L6 11l2.5 2.5"/>') },
    { id: "usage", label: "成本与用量", icon: navSvg('<path d="M3 12.5V8.5M6.5 12.5V5.5M10 12.5V7M13.5 12.5V3.5"/>') },
    { id: "gateway", label: "网关", icon: navSvg('<path d="M2 8h2.5l1.5-4 2.5 8 1.5-4H14"/>') },
    { id: "settings", label: "设置", icon: navSvg('<circle cx="8" cy="8" r="2.2"/><path d="M8 2.2v1.3M8 12.5v1.3M2.2 8h1.3M12.5 8h1.3M3.9 3.9l.9.9M11.2 11.2l.9.9M12.1 3.9l-.9.9M4.8 11.2l-.9.9"/>') }
  ];

  var PAGE_META = {
    overview: ["总览", "运行概况"],
    agents: ["Agent 接入", "客户端配置"],
    providers: ["模型服务", "账号与可用性"],
    routing: ["路由策略", "调度与预算"],
    usage: ["成本与用量", "费用与性能"],
    gateway: ["网关", "追踪与演练"],
    settings: ["设置", "运行环境"]
  };

  var SUPPORTED_AGENTS = [
    "vscode", "vscode-insiders", "vscodium",
    "cursor", "cursor-local",
    "claude", "opencode", "gemini", "qwen", "cline", "goose", "kimi",
    "codex", "antigravity", "agy"
  ];

  var store = {
    page: "overview",
    loading: true,
    state: null,
    providers: null,
    upstream: null,
    quotas: [],
    routing: null,
    tasks: [],
    groups: [],
    probes: {},
    probingAll: false,
    modelTests: Object.create(null),
    taskKey: "",
    taskKeyName: "",
    usage: null,
    trace: null,
    consoleAgents: [],
    errors: [],
    providerSearch: "",
    agentBusy: {},
    injectAgent: "",
    injectProvider: "",
    injectModel: "",
    injectAccount: "",
    groupEdit: "",
    groupDraftMembers: null,
    oauthSignIn: null,
    oauthBusy: false,
    playground: {
      agent: "vscode",
      model: "",
      taskKey: "",
      prompt: "请用一句话回复 OK，用于验证 ModelFuse 网关路由。",
      busy: false,
      result: null
    },
    providerDraft: {
      id: "",
      name: "",
      baseURL: "",
      apiKey: "",
      protocol: "chat",
      billing: "payg",
      inputPrice: "",
      outputPrice: "",
      quotaUSD: "",
      expiresUntil: "",
      models: "",
      editing: false
    }
  };

  function $(selector, parent) { return (parent || document).querySelector(selector); }
  function $all(selector, parent) { return Array.prototype.slice.call((parent || document).querySelectorAll(selector)); }
  function esc(value) {
    return String(value === undefined || value === null ? "" : value)
      .replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;").replace(/'/g, "&#039;");
  }
  function first(value, fallback) { return value === undefined || value === null || value === "" ? fallback : value; }
  function money(value) {
    var n = Number(value || 0);
    if (!isFinite(n) || n === 0) return "$0.00";
    var abs = Math.abs(n);
    if (abs < 0.0005) return "$" + n.toFixed(6);
    if (abs < 0.01) return "$" + n.toFixed(4);
    return "$" + n.toFixed(2);
  }
  function number(value) {
    var n = Number(value || 0);
    if (!isFinite(n)) return "0";
    return n.toLocaleString("zh-CN", { maximumFractionDigits: 1 });
  }
  function percent(value) {
    var n = Math.max(0, Math.min(100, Number(value || 0)));
    return Math.round(n) + "%";
  }
  function fmtTokens(n) {
    var v = Number(n || 0);
    if (!isFinite(v) || v <= 0) return "0";
    if (v >= 1000000) return (v / 1000000).toFixed(2) + "M";
    if (v >= 1000) return (v / 1000).toFixed(v >= 100000 ? 0 : 1) + "k";
    return String(Math.round(v));
  }
  function routeCacheStats(route) {
    var list = route && Array.isArray(route.usage) ? route.usage : [];
    var read = 0, uncached = 0, write = 0, known = false;
    list.forEach(function (u) {
      if (!u || u.cache_unknown) return;
      var cr = Number(u.cache_read || 0);
      var inp = Number(u.in || 0);
      var cw = Number(u.cache_write || 0);
      if (cr > 0 || inp > 0 || cw > 0) {
        known = true;
        read += cr;
        uncached += inp;
        write += cw;
      }
    });
    var total = read + uncached + write;
    if (!known || total <= 0) return null;
    return { read: read, uncached: uncached, write: write, total: total, rate: Math.round((read / total) * 1000) / 10 };
  }
  function globalContextAndCacheStats(routes) {
    var list = Array.isArray(routes) ? routes : [];
    var cacheRead = 0, cacheTotal = 0, cacheSamples = 0;
    var latestPrompt = null;
    var maxContextTokens = 0, maxContextWindow = 0;

    var uTotals = (store.usage && store.usage.totals) || null;
    if (uTotals) {
      var uRead = Number(uTotals.cacheRead || uTotals.cache_read || 0);
      var uIn = Number(uTotals.input || uTotals.in || 0);
      var uWrite = Number(uTotals.cacheWrite || uTotals.cache_write || 0);
      if (uRead + uIn + uWrite > 0) {
        cacheRead = uRead;
        cacheTotal = uRead + uIn + uWrite;
        cacheSamples = Number(uTotals.calls || 1);
      }
    }

    var traceRead = 0, traceTotal = 0, traceSamples = 0;
    list.forEach(function (r) {
      var cs = routeCacheStats(r);
      if (cs) {
        traceRead += cs.read;
        traceTotal += cs.total;
        traceSamples++;
      }
      if (r && r.prompt && Number(r.prompt.tokens) > 0 && Number(r.prompt.window) > 0) {
        var t = Number(r.prompt.tokens);
        var w = Number(r.prompt.window);
        var pct = Math.min(100, Math.round((t / w) * 1000) / 10);
        latestPrompt = {
          agent: first(r.agent, "Agent"),
          model: first(r.served, r.model),
          tokens: t,
          window: w,
          turns: Number(r.prompt.turns || 0),
          pct: pct
        };
        if (t > maxContextTokens) {
          maxContextTokens = t;
          maxContextWindow = w;
        }
      }
    });
    if (cacheTotal <= 0 && traceTotal > 0) {
      cacheRead = traceRead;
      cacheTotal = traceTotal;
      cacheSamples = traceSamples;
    }
    var cacheRate = cacheTotal > 0 ? Math.round((cacheRead / cacheTotal) * 1000) / 10 : null;
    return {
      cacheRate: cacheRate,
      cacheRead: cacheRead,
      cacheTotal: cacheTotal,
      cacheSamples: cacheSamples,
      latestPrompt: latestPrompt,
      maxContextTokens: maxContextTokens,
      maxContextWindow: maxContextWindow
    };
  }
  function initials(name) {
    var text = String(first(name, "MF")).trim();
    return text.length <= 2 ? text.toUpperCase() : text.slice(0, 2).toUpperCase();
  }
  function fmtTime(val) {
    if (!val) return "—";
    var d = new Date(val);
    if (isNaN(d.getTime())) return "—";
    return d.toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit" });
  }
  function fmtShortTime(val) {
    if (!val) return "—";
    var d = new Date(val);
    if (isNaN(d.getTime())) return "—";
    return d.toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  }
  function fmtCountdown(val) {
    if (!val) return "未设置到期时间";
    var target = new Date(val).getTime();
    if (isNaN(target)) return "—";
    var diff = target - Date.now();
    if (diff <= 0) return "即将重置 / 已到期";
    var days = Math.floor(diff / 86400000);
    var hours = Math.floor((diff % 86400000) / 3600000);
    var mins = Math.floor((diff % 3600000) / 60000);
    if (days > 0) return days + " 天 " + hours + " 小时后到期";
    return hours + " 小时 " + mins + " 分钟后重置";
  }
  function copyText(text, label) {
    if (!text) return;
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(function () {
        toast((label || "内容") + "已复制到剪贴板");
      }).catch(function () { toast("复制失败，请手动选择复制"); });
    } else {
      toast("当前环境不支持自动剪贴板，请手动复制");
    }
  }
  function hostOf(provider) {
    var raw = first(provider.host, first(provider.chat, first(provider.responses, first(provider.anthropic, first(provider.gemini, "")))));
    try { return raw ? new URL(raw).host + (new URL(raw).pathname !== "/" ? new URL(raw).pathname : "") : "本地模型服务"; }
    catch (_) { return raw || "本地模型服务"; }
  }
  function providerModels(provider) { return Array.isArray(provider && provider.models) ? provider.models : []; }
  function modelID(model) {
    return typeof model === "string" ? model : first(model && model.id, first(model && model.model, ""));
  }
  function selectableModels(provider) {
    return providerModels(provider).filter(function (model) { return model.on !== false; }).map(function (model) {
      var id = modelID(model);
      return { value: id, label: id };
    }).filter(function (model) { return !!model.value; });
  }
  function providerAccounts(provider) {
    var out = [];
    if (provider && provider.account) out.push(provider.account);
    if (provider && Array.isArray(provider.accounts)) out = out.concat(provider.accounts);
    return out;
  }
  function fieldOf(agent, key) {
    var fields = Array.isArray(agent && agent.fields) ? agent.fields : [];
    var hit = fields.find(function (f) { return f.key === key; });
    return hit ? hit.value : "";
  }
  function currentModel(agent) {
    var served = fieldOf(agent, "servedModel");
    var def = fieldOf(agent, "model");
    var req = fieldOf(agent, "requestModel");
    if (def) return def;
    if (served) return served;
    if (req) return req;
    var fields = Array.isArray(agent && agent.fields) ? agent.fields : [];
    var m = fields.find(function (field) { return /model|模型/i.test(String(field.key || "") + " " + String(field.label || "")); });
    return m && m.value ? m.value : "未绑定网关模型";
  }
  function currentAccount(agent) {
    return first(fieldOf(agent, "account"), first(fieldOf(agent, "configuredAccount"), "默认首选账号 / Key"));
  }
  function currentProviderName(agent) {
    var prov = fieldOf(agent, "provider");
    if (prov) return prov;
    var m = currentModel(agent);
    if (m.indexOf("/") > 0) return m.split("/")[0];
    return "—";
  }
  function isPlanProvider(provider) {
    return provider && (provider.billing === "plan" || !!provider.account);
  }
  function providerActiveKeyLabel(provider) {
    if (!provider) return "—";
    if (provider.account && provider.account.user) return provider.account.user;
    var keys = Array.isArray(provider.keyList) ? provider.keyList : [];
    var active = keys.find(function (k) { return k.active && k.on !== false; }) || keys.find(function (k) { return k.on !== false; }) || keys[0];
    if (!active) return provider.key && provider.key.masked ? provider.key.masked : "默认 Key";
    return active.name ? (active.name + " (" + first(active.masked, active.id) + ")") : first(active.masked, active.id);
  }
  function quotaCardsForProvider(providerID) {
    var list = Array.isArray(store.quotas) ? store.quotas : [];
    return list.filter(function (q) { return q && (q.provider === providerID || String(q.provider || "").indexOf(providerID + "/") === 0); });
  }
  function providerAvailability(provider) {
    if (!provider || provider.off) return { cls: "", label: "已停用", detail: "已手动停用，不参与网关转发" };
    var mTest = store.modelTests[provider.id];
    var probe = store.probes[provider.id];
    var rests = Array.isArray(provider.accountRests) ? provider.accountRests : [];
    var keyResting = (provider.keyList || []).find(function (k) { return k.rest; });
    var upMap = (store.upstream && store.upstream.providers) || {};
    var vendors = (store.upstream && store.upstream.vendors) || [];
    var vendorID = upMap[provider.id];
    var vendorIssue = vendorID ? vendors.find(function (v) { return v.id === vendorID && v.status && v.status !== "none" && v.status !== "operational"; }) : null;
    var routes = (store.trace && Array.isArray(store.trace.routes)) ? store.trace.routes : [];
    var recentServedOK = routes.some(function (r) {
      return r.done && r.status >= 200 && r.status < 300 && !r.error &&
             (r.provider === provider.id || String(r.served || "").indexOf(provider.id + "/") === 0);
    });

    if (mTest && !mTest.busy && mTest.ok) return { cls: "ok", label: "服务可用", detail: mTest.message };
    if (recentServedOK) return { cls: "ok", label: "服务可用", detail: "近期网关真实转发响应正常 (200 OK)" };
    if (mTest && !mTest.busy && !mTest.ok) return { cls: "error", label: "连通异常", detail: mTest.message };
    if (probe && probe.error) return { cls: "error", label: "目录检测失败", detail: probe.error };
    if (vendorIssue) return { cls: "warn", label: "官方状态波动", detail: first(vendorIssue.description, vendorID + " 状态异常") };
    if (rests.length || keyResting) return { cls: "warn", label: "限流冷却中", detail: "部分账号触发限流或故障，正在短暂冷却" };
    if (mTest && !mTest.busy && mTest.ok) return { cls: "ok", label: "服务可用", detail: mTest.message };
    if (probe && probe.count > 0) return { cls: "ok", label: "目录可读", detail: "已探测到 " + probe.count + " 个可用模型" };
    if (providerModels(provider).length > 0 || provider.fetched) return { cls: "ok", label: "已就绪", detail: "已加载 " + providerModels(provider).length + " 个模型" };
    return { cls: "info", label: "待检测", detail: "点击「检测目录」或「测试模型」验证连通性" };
  }

  function isInterruptedRoute(route) {
    if (!route) return false;
    var err = String(route.error || "");
    if (/connection lost mid-reply|unexpected EOF|stream.*interrupt|context canceled|broken pipe|reset by peer/i.test(err) && !route.canceled) return true;
    return !!(route.done && route.flow > 0 && route.out > 0 && route.error && !route.canceled);
  }
  function isBudgetStoppedRoute(route) {
    var err = String((route && route.error) || "");
    var triesErr = ((route && route.tries) || []).map(function (t) { return String(t.error || "") + " " + String(t.fail || ""); }).join(" ");
    return /budget|pay-as-you-go|spending limit|cost limit|按量/i.test(err + " " + triesErr);
  }
  function routeSpeed(route) {
    if (!route || !(route.flow > 0) || !(route.out > 0)) return 0;
    return (route.out * 1000) / route.flow;
  }
  function routeTTFT(route) {
    if (!route) return 0;
    return route.ttft > 0 ? route.ttft : (route.firstText > 0 ? route.firstText : (route.firstReasoning > 0 ? route.firstReasoning : 0));
  }

  function classifyFailReason(attempt, seat) {
    var raw = String(first(attempt.error, first(attempt.fail, ""))).trim();
    var st = Number(attempt.status || 0);
    if (/subscription quota exhausted/i.test(raw)) return "本地订阅剩余额度为 $0.00（额度不足）";
    if (/simple routing paused pay-as-you-go/i.test(raw)) return "今日按量费用已达上限，系统自动熔断拦截按量请求";
    if (/limit|spending|budget/i.test(raw) && st === 429) {
      if (/pay-as-you-go|cost|\$/i.test(raw)) return "达到费用预算上限（" + raw + "）";
      return "触发速率或配额限制（HTTP 429 · " + raw + "）";
    }
    if (st === 429 || /quota|insufficient|余额不足|额度/i.test(raw)) {
      return (seat && seat.billing === "plan" ? "订阅账号额度耗尽或触发限流" : "上游触发限流或余额不足") + (raw ? "（" + raw + "）" : "（HTTP 429）");
    }
    if (st === 401 || st === 403) return "API Key 或账号鉴权被拒绝（HTTP " + st + (raw ? " · " + raw : "") + "）";
    if (st >= 500) return "上游模型服务故障/过载（HTTP " + st + (raw ? " · " + raw : "") + "）";
    if (/connection lost mid-reply/i.test(raw)) return "流式输出中途连接断开（断流）";
    if (raw) return (st ? "HTTP " + st + " · " : "") + raw;
    return st ? ("请求返回 HTTP " + st) : "请求未成功";
  }

  // Generate human-readable step-by-step routing & switch explanations (Requirement #5)
  function explainRoute(route) {
    var steps = [];
    var order = Array.isArray(route && route.order) ? route.order : [];
    var tries = Array.isArray(route && route.tries) ? route.tries : [];
    if (route && route.callerKeyName) {
      var cleanTask = String(route.callerKeyName).replace(/^simple-task\/(no-payg\/)?/, "");
      steps.push({ cls: "skip", text: "任务密钥调用：归属任务「" + cleanTask + "」" });
    }
    if (order.length > 1) {
      var firstSeat = order[0];
      var whyFirst = [];
      if (firstSeat.billing === "plan") {
        whyFirst.push("订阅额度优先");
        if (firstSeat.expires) whyFirst.push("临期优先（" + fmtCountdown(firstSeat.expires) + "）");
        if (typeof firstSeat.balance === "number") whyFirst.push("剩余约 " + money(firstSeat.balance));
      } else if (firstSeat.billing === "payg") {
        var skippedPlans = order.slice(1).filter(function (s) { return s.billing === "plan"; });
        if (skippedPlans.length) whyFirst.push("订阅账号均在冷却或额度已满，直接启用按量兜底");
      }
      if (whyFirst.length) {
        steps.push({
          cls: "ok",
          text: "候选排序首选：" + first(firstSeat.name, firstSeat.provider) + (firstSeat.who ? " [" + firstSeat.who + "]" : "") + " — " + whyFirst.join("，")
        });
      }
      order.forEach(function (s) {
        if (s.rest) {
          steps.push({
            cls: "skip",
            text: "后置冷却候选：" + first(s.name, s.provider) + (s.who ? " [" + s.who + "]" : "") + " 因前序失败处于冷却期，排至队尾"
          });
        } else if (s.billing === "plan" && typeof s.balance === "number" && s.balance <= 0) {
          steps.push({
            cls: "skip",
            text: "后置耗尽订阅：" + first(s.name, s.provider) + (s.who ? " [" + s.who + "]" : "") + " 订阅剩余额度为 $0.00"
          });
        }
      });
    }

    tries.forEach(function (attempt, idx) {
      var seat = order.find(function (c) { return c.id === attempt.id && (!attempt.model || attempt.model === c.model); }) ||
                 order.find(function (c) { return c.id === attempt.id; }) || {};
      var targetName = [first(seat.name, first(seat.provider, route.provider)), first(attempt.model, seat.model)].filter(Boolean).join("/");
      var who = seat.who ? "（账号/Key: " + seat.who + "）" : "";
      var billingTag = seat.billing === "plan" ? "[订阅] " : (seat.billing === "payg" ? "[按量] " : "");
      var ok = attempt.done && attempt.status >= 200 && attempt.status < 300 && !attempt.error && !attempt.fail;

      if (ok) {
        var prefix = idx > 0 ? ("自动切换成功（第 " + (idx + 1) + " 跳）：") : "首选命中：";
        var perfParts = [];
        if (attempt.ttft > 0 || attempt.firstText > 0) perfParts.push("首字 " + number(first(attempt.ttft, attempt.firstText)) + " ms");
        if (attempt.ms > 0) perfParts.push("总耗时 " + number(attempt.ms) + " ms");
        steps.push({
          cls: idx > 0 ? "switch" : "ok",
          text: prefix + billingTag + targetName + who + (perfParts.length ? " · " + perfParts.join("，") : "")
        });
      } else if (!attempt.done && !route.done) {
        steps.push({ cls: "ok", text: "请求进行中：" + billingTag + targetName + who });
      } else {
        var reason = classifyFailReason(attempt, seat);
        var nextHint = attempt.kept
          ? " -> 为保留 Prompt 缓存，原账号短暂退避重试一次"
          : (idx < tries.length - 1 ? " -> 自动切换下一候选账号/模型" : " -> 无更多可用候选，返回错误");
        steps.push({
          cls: attempt.kept ? "switch" : "fail",
          text: "尝试 #" + (idx + 1) + " 失败：" + billingTag + targetName + who + "（原因：" + reason + "）" + nextHint
        });
      }
    });

    if (!tries.length && route && route.error) {
      steps.push({
        cls: "fail",
        text: "网关拦截（未发往上游）：" + classifyFailReason({ status: route.status, error: route.error }, null)
      });
    }
    if (isInterruptedRoute(route)) {
      steps.push({
        cls: "fail",
        text: "流式断流：已输出 " + number(route.out) + " tokens 后连接中断（" + first(route.error, "未收到结束标记") + "）"
      });
    }
    return steps;
  }

  function pageFromURL() {
    var value = new URLSearchParams(location.search).get("view");
    return NAV.some(function (item) { return item.id === value; }) ? value : "overview";
  }
  function toast(message) {
    var node = $(".toast");
    if (!node) return;
    node.textContent = message;
    node.classList.add("show");
    clearTimeout(toast.timer);
    toast.timer = setTimeout(function () { node.classList.remove("show"); }, 3200);
  }
  function setPage(page) {
    store.page = page;
    history.replaceState(null, "", "?view=" + encodeURIComponent(page));
    render();
  }
  function stateOrEmpty() { return store.state || { agents: [], clients: [], served: 0, settings: {} }; }
  function consoleAgentsOrEmpty() { return Array.isArray(store.consoleAgents) ? store.consoleAgents : []; }
  function providersOrEmpty() { return store.providers || { providers: [], gateway: {} }; }

  async function loadData(silent) {
    if (!silent) {
      store.loading = true;
      render();
    }
    var jobs = [
      ["state", "/api/state"],
      ["consoleAgents", "/api/model-fuse/agents"],
      ["providers", "/api/providers"],
      ["upstream", "/api/upstream"],
      ["quotas", "/api/usage/quotas?asked=1"],
      ["routing", "/api/simple-routing"],
      ["tasks", "/api/simple-routing/tasks"],
      ["groups", "/api/model-fuse/groups"],
      ["usage", "/api/usage?period=today"],
      ["trace", "/api/gateway/trace?after=0"]
    ];
    var results = await Promise.all(jobs.map(function (job) {
      return api.get(job[1]).then(function (data) { return { key: job[0], data: data }; })
        .catch(function (error) { return { key: job[0], error: error }; });
    }));
    store.errors = [];
    results.forEach(function (result) {
      if (result.error) {
        if (result.key === "providers") store.errors.push(result.error.message);
        return;
      }
      if (result.key === "consoleAgents") {
        store.consoleAgents = result.data && Array.isArray(result.data.agents) ? result.data.agents : [];
      } else if (result.key === "quotas") {
        store.quotas = Array.isArray(result.data) ? result.data : [];
      } else {
        store[result.key] = result.data;
      }
    });
    store.loading = false;
    render();
  }

  function quotaForAccount(providerID, user) {
    var quotas = Array.isArray(store.quotas) ? store.quotas : [];
    var u = String(user || "").toLowerCase();
    return quotas.find(function (q) {
      return q.provider === providerID && String(q.user || "").toLowerCase() === u;
    }) || null;
  }

  function quotaWindowLabel(name) {
    var s = String(name || "").toLowerCase();
    if (s === "5 hours" || s === "5h") return "5 小时额度";
    if (s === "7 days" || s === "7d") return "7 天额度";
    if (s === "daily" || s === "1 day") return "每日额度";
    if (s === "monthly") return "每月额度";
    return name || "额度窗口";
  }

  function renderQuotaBars(q, providerID, user) {
    if (!q) return '<div class="meta" style="margin-top:4px">暂未读取到额度窗口（可点击「刷新额度」同步）</div>';
    var ws = Array.isArray(q.windows) ? q.windows : [];
    var parts = [];
    ws.forEach(function (w) {
      var used = Math.max(0, Math.min(100, Number(w.used || 0)));
      var rem = Math.round(100 - used);
      var cls = rem <= 10 ? "danger" : (rem <= 30 ? "warn" : "ok");
      var resetText = w.resetsAt ? (fmtCountdown(w.resetsAt).replace(/后到期$/, "后重置")) : "";
      parts.push(
        '<div class="quota-bar-row">' +
          '<div class="quota-bar-head">' +
            '<span>' + esc(quotaWindowLabel(w.name)) + (resetText ? ' · ' + esc(resetText) : '') + '</span>' +
            '<b class="' + cls + '">' + (rem <= 0 ? '已耗尽 0%' : ('剩余 ' + rem + '%')) + '</b>' +
          '</div>' +
          '<div class="quota-track"><div class="quota-fill ' + cls + '" style="width:' + rem + '%"></div></div>' +
        '</div>'
      );
    });
    if (q.balance) {
      parts.push('<div class="quota-bar-head"><span>账户余额</span><b class="ok">' + esc(q.balance) + '</b></div>');
    }
    var pid = first(providerID, q.provider);
    var usr = first(user, q.user);
    if (q.resets && q.resets.count > 0) {
      var expText = q.resets.until ? (" · 最早到期 " + fmtTime(q.resets.until)) : "";
      var firstCardID = (Array.isArray(q.resets.each) && q.resets.each.length && q.resets.each[0].id) ? q.resets.each[0].id : "";
      var autoList = ((stateOrEmpty().settings || {}).codexAutoReset) || [];
      var autoOn = Array.isArray(autoList) && autoList.indexOf(usr) >= 0;
      parts.push(
        '<div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;margin-top:3px;padding-top:6px;border-top:1px dashed var(--border)">' +
          '<span style="font-size:11.5px;color:var(--text)">重置卡：<b class="ok">' + number(q.resets.count) + ' 张可用</b><span class="meta">' + esc(expText) + '</span></span>' +
          '<div class="toolbar">' +
            (pid === "codex" && !q.resets.byWindow ? (
              '<button class="chip-button" data-codex-reset="' + esc(usr) + '" data-reset-credit="' + esc(firstCardID) + '" data-reset-provider="' + esc(pid) + '">使用重置卡</button>' +
              '<button class="chip-button ' + (autoOn ? 'active' : '') + '" data-codex-autoreset="' + esc(usr) + '" data-autoreset-on="' + (autoOn ? '0' : '1') + '">' + (autoOn ? '自动用卡: 开' : '自动用卡: 关') + '</button>'
            ) : '') +
          '</div>' +
        '</div>'
      );
    } else if (pid === "codex") {
      parts.push('<div class="meta" style="font-size:11px;margin-top:2px">重置卡：当前未检测到可用重置卡</div>');
    }
    if (q.until) {
      parts.push('<div class="meta" style="font-size:11px">订阅到期：' + esc(fmtTime(q.until)) + '（' + esc(fmtCountdown(q.until)) + '）</div>');
    }
    if (q.error) {
      parts.push('<div class="meta" style="color:var(--danger);font-size:11px">额度读取提示：' + esc(q.error) + '</div>');
    }
    return parts.length ? ('<div class="quota-bars">' + parts.join("") + '</div>') : '';
  }

  function soonestQuotaSummary() {
    var providers = providersOrEmpty().providers || [];
    var quotas = Array.isArray(store.quotas) ? store.quotas : [];
    var items = [];

    providers.filter(isPlanProvider).forEach(function (p) {
      (p.keyList || []).forEach(function (k) {
        var bal = k.balance;
        if (!bal) return;
        var left = typeof bal.left === "number" ? bal.left : null;
        var exp = Array.isArray(bal.expiring) && bal.expiring.length ? bal.expiring[0].ends : bal.next;
        items.push({
          title: first(p.name, p.id) + (k.name ? " · " + k.name : ""),
          leftText: left !== null ? money(left) : "未知",
          exhausted: left !== null && left <= 0,
          expiresAt: exp || null
        });
      });
    });

    quotas.forEach(function (q) {
      var ws = Array.isArray(q.windows) ? q.windows : [];
      ws.forEach(function (w) {
        var remPct = w.used != null ? Math.max(0, 100 - Number(w.used)) : null;
        items.push({
          title: first(q.name, q.provider) + (q.user ? " · " + q.user : ""),
          leftText: remPct !== null ? ("剩余 " + Math.round(remPct) + "%") : first(q.balance, "订阅窗口"),
          exhausted: remPct !== null && remPct <= 0,
          expiresAt: w.resetsAt || q.until || null
        });
      });
      if (!ws.length && q.balance) {
        var expPart = Array.isArray(q.balanceSplit) && q.balanceSplit.length ? q.balanceSplit[0].expires : q.until;
        items.push({
          title: first(q.name, q.provider) + (q.user ? " · " + q.user : ""),
          leftText: q.balance,
          exhausted: /^≈?[$¥]-|^≈?[$¥]0\.00$/.test(String(q.balance)),
          expiresAt: expPart || null
        });
      }
    });

    items.sort(function (a, b) {
      if (a.exhausted !== b.exhausted) return a.exhausted ? 1 : -1;
      var ta = a.expiresAt ? new Date(a.expiresAt).getTime() : Infinity;
      var tb = b.expiresAt ? new Date(b.expiresAt).getTime() : Infinity;
      return ta - tb;
    });
    return items;
  }

  function customSelect(id, options, placeholder, selectedValue) {
    var selected = options.find(function (option) { return option.value === selectedValue; }) ||
                   (options.length ? options[0] : { value: "", label: placeholder });
    var choices = options.map(function (option) {
      return '<button type="button" class="custom-option" data-custom-option="' + esc(id) + '" data-value="' + esc(option.value) + '">' + esc(option.label) + '</button>';
    }).join("");
    return '<div class="custom-select" data-custom-select="' + esc(id) + '">' +
      '<button type="button" class="custom-select-trigger" data-custom-trigger="' + esc(id) + '" aria-haspopup="listbox" aria-expanded="false"><span>' + esc(selected.label) + '</span><i></i></button>' +
      '<div class="custom-options" role="listbox">' + (choices || '<span class="custom-option-empty">' + esc(placeholder) + '</span>') + '</div>' +
      '<input type="hidden" id="' + esc(id) + '" value="' + esc(selected.value) + '">' +
      '</div>';
  }

  function pageHead(eyebrow, title, lede, actions) {
    return '<div class="page-head"><div><div class="eyebrow">' + eyebrow + '</div><h1>' + title + '</h1><p class="page-lede">' + lede + '</p></div><div class="toolbar">' + (actions || "") + '</div></div>';
  }
  function panel(title, body, extra, cls) {
    return '<section class="panel ' + (cls || "") + '"><div class="panel-head"><div class="panel-title"><h2>' + title + '</h2>' + (extra ? '<span>' + extra + '</span>' : "") + '</div></div>' + body + '</section>';
  }
  function stat(label, value, foot, color, rightBadge) {
    return '<div class="panel stat-card"><div class="stat-label"><span>' + label + '</span>' + (rightBadge || "") + '</div><div class="stat-value ' + (color || "") + '">' + value + '</div><div class="stat-foot">' + foot + '</div></div>';
  }
  function empty(title, text) { return '<div class="empty"><strong>' + title + '</strong>' + text + '</div>'; }

  // Reusable Quick Model & Account Switcher Strip (Requirement #1 & #3)
  function renderQuickSwitchStrip() {
    var agents = consoleAgentsOrEmpty();
    var selectableAgents = agents.filter(function (a) { return SUPPORTED_AGENTS.includes(a.id); });
    var nonProtected = selectableAgents.filter(function (a) { return a.id !== "antigravity"; });
    var defaultAgent = store.injectAgent || (nonProtected[0] && nonProtected[0].id) || (selectableAgents[0] && selectableAgents[0].id) || "";
    var agentOptions = selectableAgents.map(function (a) {
      var tag = a.id === "antigravity" ? " (保留原环境)" : "";
      return { value: a.id, label: first(a.name, a.id) + tag };
    });

    var providers = (providersOrEmpty().providers || []).filter(function (p) { return !p.off && providerModels(p).length; });
    var groups = store.groups || [];
    var providerOptions = providers.map(function (p) {
      return { value: p.id, label: first(p.name, p.id) + (isPlanProvider(p) ? " [订阅]" : " [按量]") };
    });
    if (groups.length) providerOptions.push({ value: "@groups", label: "⇄ 多服务智能路由组" });

    var chosenProv = providerOptions.find(function (p) { return p.value === store.injectProvider; }) || providerOptions[0] || { value: "" };
    var activeProvObj = providers.find(function (p) { return p.id === chosenProv.value; });
    var modelOptions = chosenProv.value === "@groups"
      ? groups.map(function (g) { return { value: "group/" + g.id, label: g.name + " (" + (g.members || []).length + " 节点)" }; })
      : selectableModels(activeProvObj);

    var accountOptions = [{ value: "", label: "自动按策略选账号 / Key" }];
    if (activeProvObj && activeProvObj.account && Array.isArray(activeProvObj.account.logins) && activeProvObj.account.logins.length) {
      activeProvObj.account.logins.filter(function (l) { return !l.off; }).forEach(function (l) {
        accountOptions.push({
          value: "oauth:" + first(activeProvObj.account.agent, activeProvObj.id) + ":" + l.user,
          label: l.user + (l.plan ? " (" + l.plan + ")" : "") + (l.active ? " (当前首选)" : "")
        });
      });
    } else if (activeProvObj && Array.isArray(activeProvObj.keyList) && activeProvObj.keyList.length) {
      activeProvObj.keyList.filter(function (k) { return k.on !== false; }).forEach(function (k) {
        accountOptions.push({
          value: k.id,
          label: (k.name ? k.name + " · " : "") + first(k.masked, k.id) + (k.active ? " (当前首选)" : "")
        });
      });
    }

    return '<div class="panel section-gap"><div class="panel-head"><div class="panel-title"><h2>快速切换模型与账号</h2><span>写入 ModelFuse 独立隔离目录，不修改外部客户端原配置</span></div></div>' +
      '<div class="quick-switch-bar">' +
        '<div class="field"><label>目标 Agent</label>' + customSelect("inject-agent", agentOptions, "暂无可配置 Agent", defaultAgent) + '</div>' +
        '<div class="field"><label>模型服务 / 路由组</label>' + customSelect("inject-provider", providerOptions, "请先添加模型服务", chosenProv.value) + '</div>' +
        '<div class="field"><label>切换模型</label>' + customSelect("inject-model", modelOptions, "没有可选模型", store.injectModel) + '</div>' +
        '<div class="field"><label>指定首选账号 / Key</label>' + customSelect("inject-account", accountOptions, "默认账号", store.injectAccount) + '</div>' +
        '<div class="toolbar"><button class="primary-button" data-action="inject-agent"' + (defaultAgent && modelOptions.length ? '' : ' disabled') + '>保存网关配置</button></div>' +
      '</div></div>';
  }

  function renderTraceCard(route) {
    var steps = explainRoute(route);
    var ttft = routeTTFT(route);
    var speed = routeSpeed(route);
    var interrupted = isInterruptedRoute(route);
    var budgetStopped = isBudgetStoppedRoute(route);
    var tries = Array.isArray(route.tries) ? route.tries : [];
    var lastTry = tries.length ? tries[tries.length - 1] : null;
    var order = Array.isArray(route.order) ? route.order : [];
    var hitSeat = lastTry ? (order.find(function (c) { return c.id === lastTry.id; }) || {}) : {};
    var hitTarget = lastTry ? ([first(hitSeat.name, first(hitSeat.provider, route.provider)), first(lastTry.model, route.served)].filter(Boolean).join("/")) : first(route.served, route.model);
    var hitWho = first(hitSeat.who, "");

    var badgeCls = "ok";
    var badgeText = "200 正常完成";
    if (route.canceled) { badgeCls = ""; badgeText = "客户端取消"; }
    else if (!route.done) { badgeCls = "info"; badgeText = "流式传输中"; }
    else if (interrupted) { badgeCls = "error"; badgeText = "流式断流"; }
    else if (budgetStopped && (route.error || (route.status >= 400))) { badgeCls = "warn"; badgeText = "预算熔断停止"; }
    else if (route.error || route.status >= 400) { badgeCls = "error"; badgeText = "失败 HTTP " + first(route.status, "ERR"); }
    else if (tries.length > 1) { badgeCls = "warn"; badgeText = "故障切换成功 (" + tries.length + " 跳)"; }

    return '<div class="trace-card">' +
      '<div class="trace-head">' +
        '<div class="trace-flow">' +
          '<span class="badge info">' + esc(first(route.agent, "Agent")) + '</span>' +
          '<span class="mono">' + esc(first(route.model, "默认模型")) + '</span>' +
          '<span class="meta">→</span>' +
          '<b>' + esc(hitTarget || "未命中上游") + '</b>' +
          (hitWho ? '<span class="badge">' + esc("账号: " + hitWho) + '</span>' : '') +
          '<span class="badge ' + badgeCls + '">' + esc(badgeText) + '</span>' +
        '</div>' +
        '<div class="trace-metrics">' +
          (route.prompt && route.prompt.window > 0 ? '<span>上下文: <b>' + esc(fmtTokens(route.prompt.tokens)) + '/' + esc(fmtTokens(route.prompt.window)) + ' (' + Math.round((route.prompt.tokens / route.prompt.window) * 100) + '%)</b></span>' : '') +
          (function () {
            var cs = routeCacheStats(route);
            return cs ? '<span>缓存命中: <b class="' + (cs.rate >= 50 ? 'accent-text' : (cs.rate >= 20 ? 'amber-text' : '')) + '">' + cs.rate + '%</b></span>' : '';
          })() +
          '<span>首字: <b>' + (ttft > 0 ? number(ttft) + ' ms' : '—') + '</b></span>' +
          '<span>速度: <b>' + (speed > 0 ? number(speed) + ' tok/s' : '—') + '</b></span>' +
          (route.priced && route.cost > 0 ? '<span>费用: <b class="amber-text">' + money(route.cost) + '</b></span>' : '') +
          '<span>' + esc(fmtShortTime(route.time)) + '</span>' +
        '</div>' +
      '</div>' +
      (steps.length ? '<div class="trace-explain">' + steps.map(function (s) {
        return '<div class="trace-step ' + s.cls + '">' + esc(s.text) + '</div>';
      }).join("") + '</div>' : '') +
    '</div>';
  }

  function renderOverview() {
    var providers = providersOrEmpty();
    var list = Array.isArray(providers.providers) ? providers.providers : [];
    var gateway = providers.gateway || {};
    var routing = store.routing || {};
    var budget = routing.budgetState || {};
    var summary = routing.summary || {};
    var perf = summary.performance || {};
    var consoleAgents = consoleAgentsOrEmpty();
    var routes = store.trace && Array.isArray(store.trace.routes) ? store.trace.routes : [];

    var spent = typeof budget.spent === "number" ? budget.spent : (summary.today || 0);
    var reserved = budget.reserved || 0;
    var limit = budget.limit || routing.budget || 0;
    var spentPct = limit > 0 ? Math.min(100, (spent / limit) * 100) : 0;
    var resPct = limit > 0 ? Math.min(100 - spentPct, (reserved / limit) * 100) : 0;
    var budgetReached = (limit > 0 && (spent + reserved) >= limit - 1e-9) || routing.policy === "off";

    var quotaItems = soonestQuotaSummary();
    var nextQuota = quotaItems[0] || null;
    var healthyProviders = list.filter(function (p) { return !p.off && providerAvailability(p).cls !== "error"; }).length;

    var budgetBanner = budgetReached
      ? '<div class="callout danger" style="margin-bottom:12px"><strong>按量请求已自动停止</strong><p>' +
        (routing.policy === "off"
          ? "当前策略设为禁止按量，按量服务请求在发往上游前会被拦截，仅允许使用订阅额度。"
          : ("今日按量支出（" + money(spent) + (reserved > 0 ? " + 预留 " + money(reserved) : "") + "）已达上限 " + money(limit) + "，新的按量请求已自动停止，订阅账号不受影响。")) +
        '</p></div>'
      : '';

    var agentRows = consoleAgents.map(function (agent) {
      var model = currentModel(agent);
      var acct = currentAccount(agent);
      var prov = currentProviderName(agent);
      var badgeCls = agent.wired ? "ok" : (agent.path ? "info" : "");
      var badgeTxt = agent.wired ? "最近请求成功" : (agent.path ? "已绑定配置" : "待配置");
      return '<div class="list-row">' +
        '<div class="avatar">' + esc(initials(agent.name)) + '</div>' +
        '<div class="row-main">' +
          '<div class="row-title"><span>' + esc(first(agent.name, agent.id)) + '</span><span class="badge ' + badgeCls + '">' + esc(badgeTxt) + '</span></div>' +
          '<div class="row-sub">模型: <b class="mono">' + esc(model) + '</b> · 服务: ' + esc(prov) + ' · 账号/Key: <span class="mono">' + esc(acct) + '</span></div>' +
        '</div>' +
        '<div class="row-end"><button class="chip-button" data-quick-pick-agent="' + esc(agent.id) + '">切换模型/账号</button></div>' +
      '</div>';
    }).join("");

    var serviceRows = list.map(function (p) {
      var av = providerAvailability(p);
      var qCards = quotaCardsForProvider(p.id);
      var balText = qCards.length && qCards[0].balance ? qCards[0].balance : "";
      return '<div class="list-row">' +
        '<div class="row-main">' +
          '<div class="row-title"><span>' + esc(first(p.name, p.id)) + '</span>' +
            '<span class="badge ' + (isPlanProvider(p) ? "ok" : "warn") + '">' + (isPlanProvider(p) ? "订阅额度" : "按量计费") + '</span>' +
            '<span class="badge ' + av.cls + '">' + esc(av.label) + '</span>' +
          '</div>' +
          '<div class="row-sub">' + esc(hostOf(p)) + ' · 当前账号: <span class="mono">' + esc(providerActiveKeyLabel(p)) + '</span>' + (balText ? ' · 余额: <b class="accent-text">' + esc(balText) + '</b>' : '') + ' · ' + esc(av.detail) + '</div>' +
        '</div>' +
        '<div class="row-end"><button class="chip-button" data-provider-action="probe" data-provider-id="' + esc(p.id) + '">检测</button></div>' +
      '</div>';
    }).join("");

    var traceRows = routes.slice(-5).reverse().map(renderTraceCard).join("");

    var ctxCache = globalContextAndCacheStats(routes);
    var lp = ctxCache.latestPrompt;
    var ctxCls = lp ? (lp.pct >= 80 || lp.tokens >= 180000 ? "danger" : (lp.pct >= 50 || lp.tokens >= 100000 ? "warn" : "ok")) : "";
    var cacheCls = ctxCache.cacheRate !== null ? (ctxCache.cacheRate >= 60 ? "ok" : (ctxCache.cacheRate >= 25 ? "warn" : "danger")) : "";
    var ctxCachePanel = '<div class="grid two-equal section-gap">' +
      '<div class="panel"><div class="panel-pad">' +
        '<div class="kpi-line"><span style="color:var(--text);font-weight:600">最近会话上下文窗口</span>' +
          (lp ? '<span class="mono">' + esc(fmtTokens(lp.tokens)) + ' / ' + esc(fmtTokens(lp.window)) + ' (' + lp.pct + '%)</span>' : '<span>暂无上下文记录</span>') +
        '</div>' +
        '<div class="quota-track" style="margin-top:9px;height:6px"><div class="quota-fill ' + ctxCls + '" style="width:' + (lp ? lp.pct : 0) + '%"></div></div>' +
        '<div class="meta" style="margin-top:6px">' +
          (lp
            ? (esc(lp.agent) + ' · ' + esc(lp.model) + (lp.turns ? (' · ' + number(lp.turns) + ' 轮') : '') + (lp.tokens >= 100000 ? ' · 上下文偏重，建议适时 /compact 或新开会话以降低 529 风险' : ''))
            : '通过本地网关发送对话请求后自动显示上下文窗口占用比例与轮数') +
        '</div>' +
      '</div></div>' +
      '<div class="panel"><div class="panel-pad">' +
        '<div class="kpi-line"><span style="color:var(--text);font-weight:600">Prompt 缓存命中率</span>' +
          (ctxCache.cacheRate !== null ? '<span class="mono ' + (cacheCls === "ok" ? "accent-text" : (cacheCls === "warn" ? "amber-text" : "rose-text")) + '" style="font-weight:600">' + ctxCache.cacheRate + '%</span>' : '<span>暂无缓存统计</span>') +
        '</div>' +
        '<div class="quota-track" style="margin-top:9px;height:6px"><div class="quota-fill ' + cacheCls + '" style="width:' + (ctxCache.cacheRate !== null ? ctxCache.cacheRate : 0) + '%"></div></div>' +
        '<div class="meta" style="margin-top:6px">' +
          (ctxCache.cacheRate !== null
            ? ('命中缓存 ' + esc(fmtTokens(ctxCache.cacheRead)) + ' / 总输入 ' + esc(fmtTokens(ctxCache.cacheTotal)) + ' tokens · 会话亲和保缓存已开启')
            : '收到带缓存统计的响应后自动计算命中率（同账号粘性越高，缓存命中越高、越省 Token）') +
        '</div>' +
      '</div></div>' +
    '</div>';

    return pageHead(
      "",
      "总览",
      "查看当前 Agent 模型与账号、服务可用性、订阅临期额度、今日预算与最近路由记录。",
      '<button class="ghost-button" data-action="probe-all"' + (store.probingAll ? ' disabled' : '') + '>' + (store.probingAll ? '检测中…' : '检测服务可用性') + '</button>' +
      '<button class="primary-button" data-action="refresh">刷新</button>'
    ) +
    budgetBanner +
    '<div class="stats-grid">' +
      stat(
        "服务可用性",
        number(healthyProviders) + " / " + number(list.length),
        gateway.running ? ("网关在线 · " + first(gateway.url, "127.0.0.1:3435")) : "网关未启动或已暂停",
        healthyProviders > 0 ? "" : "rose-text"
      ) +
      stat(
        "最近到期订阅",
        nextQuota ? esc(nextQuota.leftText) : "未配置",
        nextQuota ? (esc(nextQuota.title) + " · " + esc(fmtCountdown(nextQuota.expiresAt))) : "在「模型服务」配置订阅额度与到期日",
        ""
      ) +
      stat(
        "今日按量费用",
        money(summary.today || spent) + (limit > 0 ? ' <small>/ ' + money(limit) + '</small>' : ''),
        reserved > 0 ? ("预留 " + money(reserved) + " · " + number((summary.accounts || []).length) + " 个账号") : (limit > 0 ? ("剩余预算 " + money(Math.max(0, limit - spent - reserved))) : "未设置每日上限"),
        budgetReached ? "rose-text" : ""
      ) +
      stat(
        "首字延迟 / 输出速度",
        (perf.ttftMs > 0 ? number(perf.ttftMs) + " ms" : "—") + ' · ' + (perf.outputTps > 0 ? number(perf.outputTps) + " tok/s" : "—"),
        "成功 " + number(perf.calls) + " · 失败 " + number(perf.failed) + " · 断流 " + number(perf.interrupted),
        perf.interrupted > 0 ? "rose-text" : ""
      ) +
    '</div>' +

    '<div class="panel section-gap"><div class="panel-pad">' +
      '<div class="kpi-line"><span style="color:var(--text);font-weight:600">今日按量预算进度</span><span>已用 ' + money(spent) + ' · 预留 ' + money(reserved) + ' · 上限 ' + (limit > 0 ? money(limit) : '不限') + (budget.reset ? ' · 重置 ' + fmtTime(budget.reset) : '') + '</span></div>' +
      '<div class="progress" style="margin-top:8px"><span class="' + (spentPct >= 90 || budgetReached ? "danger" : "") + '" style="width:' + spentPct + '%"></span><span class="reserved" style="width:' + resPct + '%"></span></div>' +
    '</div></div>' +

    ctxCachePanel +

    renderQuickSwitchStrip() +

    '<div class="grid two-equal section-gap">' +
      panel("Agent 当前模型与账号", '<div class="panel-clip">' + (agentRows || empty("暂未检测到本地 Agent", "安装 VS Code、Cursor CLI、Claude Code 等客户端后自动识别。")) + '</div>', number(consoleAgents.length) + " 个", "panel-clip") +
      panel("模型服务状态", '<div class="panel-clip">' + (serviceRows || empty("尚未配置模型服务", "前往「模型服务」填写 Base URL 与 API Key。")) + '</div>', number(list.length) + " 个", "panel-clip") +
    '</div>' +

    '<div class="section-gap">' +
      panel("最近请求与切换记录", '<div class="trace-list">' + (traceRows || empty("暂无请求记录", "前往「网关」演练台或通过已接入的 Agent 发起请求后在此展示。")) + '</div>', '共 ' + number(routes.length) + ' 条', "panel-clip") +
    '</div>';
  }

  function renderAgents() {
    var agents = consoleAgentsOrEmpty();
    var cards = agents.map(function (agent) {
      var isSupported = SUPPORTED_AGENTS.includes(agent.id);
      var isProtected = agent.id === "antigravity";
      var saved = !!agent.path;
      var hasCodexDirect = !!fieldOf(agent, "codexDirect");
      var hasCodexBackup = !!fieldOf(agent, "codexBackup");
      var status = agent.wired ? (hasCodexDirect ? "已直连本机配置" : "最近请求成功") : (agent.source || "未配置");
      var modelVal = currentModel(agent);
      var acctVal = currentAccount(agent);
      var provVal = currentProviderName(agent);

      var fields = (agent.fields || []).map(function (field) {
        return '<div class="agent-field"><span>' + esc(field.label) + '</span><span title="' + esc(field.value) + '">' + esc(first(field.value, "—")) + '</span></div>';
      }).join("");
      if (!fields) {
        fields = '<div class="agent-field"><span>默认模型</span><span>' + esc(modelVal) + '</span></div>' +
                 '<div class="agent-field"><span>当前账号 / Key</span><span>' + esc(acctVal) + '</span></div>';
      } else if (!fieldOf(agent, "account") && !fieldOf(agent, "configuredAccount")) {
        fields += '<div class="agent-field"><span>当前账号 / Key</span><span>' + esc(acctVal) + '</span></div>';
      }

      var actionBtns = '';
      if (agent.id === "codex") {
        actionBtns += '<button class="agent-connect-button" data-codex-direct' + (store.agentBusy.codex ? ' disabled' : '') + '>' + (hasCodexDirect ? '更新本机 Codex 配置' : '直连本机 Codex') + '</button>';
        if (hasCodexBackup) {
          actionBtns += '<button class="danger-button" data-codex-restore' + (store.agentBusy.codex ? ' disabled' : '') + '>恢复原 Codex 配置</button>';
        }
      } else if (saved && isSupported) {
        actionBtns += '<button class="agent-connect-button" data-launch="' + esc(agent.id) + '"' + (store.agentBusy[agent.id] ? ' disabled' : '') + '>启动独立会话</button>';
      }
      if (agent.launch) {
        actionBtns += '<button class="chip-button" data-copy-cmd="' + esc(agent.launch) + '">复制终端命令</button>';
      }

      return '<article class="panel agent-card">' +
        '<div class="agent-head">' +
          '<div class="avatar">' + esc(initials(agent.name)) + '</div>' +
          '<div class="row-main">' +
            '<div class="row-title"><span>' + esc(agent.name) + '</span>' +
              (isProtected ? '<span class="badge warn">原配置受保护</span>' : '') +
            '</div>' +
            '<div class="row-sub">' + esc(provVal !== "—" ? ("服务: " + provVal) : "本地隔离环境接入") + '</div>' +
          '</div>' +
          '<div class="agent-actions">' +
            '<span class="badge ' + (agent.wired ? 'ok' : (saved ? 'info' : '')) + '">' + esc(isSupported ? status : "仅检测") + '</span>' +
          '</div>' +
        '</div>' +
        '<div class="agent-fields">' + fields + '</div>' +
        (actionBtns ? '<div class="toolbar" style="margin-top:4px">' + actionBtns + '</div>' : '') +
      '</article>';
    }).join("");

    var gwURL = first((providersOrEmpty().gateway || {}).url, "http://127.0.0.1:3435");
    if (gwURL.indexOf("http") !== 0) gwURL = "http://" + gwURL;

    return pageHead(
      "接入管理",
      "Agent 接入",
      "查看每个 Agent 当前绑定的模型、服务与账号/Key，并快速切换。Codex 支持一键直连 ~/.codex/config.toml（自动备份，可随时一键恢复）；Antigravity 继续保留原配置保护。",
      '<button class="ghost-button" data-copy-cmd="' + esc(gwURL + "/v1") + '">复制 OpenAI 网关地址</button>' +
      '<button class="primary-button" data-action="refresh">刷新状态</button>'
    ) +
    renderQuickSwitchStrip() +
    '<div class="grid three-col section-gap">' + (cards || empty("没有检测到 Agent", "安装 VS Code、Cursor CLI、Claude Code、OpenCode 等支持的 Agent 后自动列出。")) + '</div>';
  }

  function renderProviders() {
    var providers = providersOrEmpty().providers || [];
    var keyword = store.providerSearch.toLowerCase();
    var filtered = providers.filter(function (provider) {
      return !keyword || (String(provider.name || provider.id) + " " + String(provider.host || "")).toLowerCase().indexOf(keyword) >= 0;
    });

    var cards = filtered.map(function (provider) {
      var models = providerModels(provider);
      var accounts = providerAccounts(provider);
      var keys = provider.keyList || [];
      var isAPI = !provider.account && (provider.chat || provider.responses || provider.anthropic || provider.gemini);
      var isPlan = isPlanProvider(provider);
      var av = providerAvailability(provider);
      var qCards = quotaCardsForProvider(provider.id);
      var liveQuotaLine = qCards.map(function (q) {
        var parts = [first(q.balance, "")];
        (q.windows || []).forEach(function (w) {
          parts.push((w.name || "窗口") + " 已用 " + Math.round(Number(w.used || 0)) + "%" + (w.resetsAt ? " (" + fmtCountdown(w.resetsAt) + ")" : ""));
        });
        return parts.filter(Boolean).join(" · ");
      }).filter(Boolean).join(" | ");

      var tools = "";
      if (provider.account) {
        var oauthAgent = first(provider.account.agent, provider.id);
        var logins = Array.isArray(provider.account.logins) && provider.account.logins.length
          ? provider.account.logins
          : (provider.account.user ? [{ user: provider.account.user, plan: provider.account.plan, active: true, off: false }] : []);
        var loginRows = logins.map(function (lg) {
          var q = quotaForAccount(oauthAgent, lg.user);
          return '<div class="key-item ' + (lg.active ? "active" : "") + '" style="flex-direction:column;align-items:stretch">' +
            '<div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap">' +
              '<div style="font-weight:600;font-size:12px">' + esc(lg.user) +
                (lg.plan ? ' <span class="badge info">' + esc(lg.plan) + '</span>' : '') +
                (lg.active ? ' <span class="badge ok">首选账号</span>' : '') +
                (lg.off ? ' <span class="badge">已停用</span>' : '') +
              '</div>' +
              '<div class="toolbar">' +
                (!lg.active && !lg.off ? '<button class="chip-button" data-oauth-action="switch" data-oauth-agent="' + esc(oauthAgent) + '" data-oauth-user="' + esc(lg.user) + '">设为首选</button>' : '') +
                '<button class="chip-button" data-oauth-action="' + (lg.off ? "on" : "off") + '" data-oauth-agent="' + esc(oauthAgent) + '" data-oauth-user="' + esc(lg.user) + '">' + (lg.off ? "启用" : "停用") + '</button>' +
                '<button class="chip-button" style="color:var(--danger)" data-oauth-action="forget" data-oauth-agent="' + esc(oauthAgent) + '" data-oauth-user="' + esc(lg.user) + '">移除</button>' +
              '</div>' +
            '</div>' +
            renderQuotaBars(q, oauthAgent, lg.user) +
          '</div>';
        }).join("");
        tools += '<details class="provider-details" open><summary>已登录官方订阅账号、剩余额度与重置卡 (' + number(logins.length) + ')</summary>' +
          (loginRows || '<div class="meta" style="margin-bottom:8px">尚未登录账号</div>') +
          '<div class="toolbar" style="margin-top:8px">' +
            '<button class="ghost-button" data-oauth-signin="' + esc(oauthAgent) + '"' + (store.oauthBusy ? ' disabled' : '') + '>添加另一个订阅账号</button>' +
            '<button class="chip-button" data-action="refresh-quotas">刷新额度与重置卡</button>' +
          '</div>' +
        '</details>';
      }
      if (isAPI) {
        var keyRows = keys.map(function (key) {
          var bal = key.balance;
          var balInfo = "";
          if (bal && typeof bal.left === "number") {
            var exp = Array.isArray(bal.expiring) && bal.expiring.length ? bal.expiring[0].until : "";
            balInfo = " · 剩余额度 " + money(bal.left) + (exp ? (" (到期 " + exp + ")") : "");
          }
          return '<div class="key-item ' + (key.active ? "active" : "") + '">' +
            '<div class="row-main">' +
              '<div style="font-weight:600;font-size:12px">' + esc(key.name || key.masked) + (key.active ? ' <span class="badge ok">首选账号</span>' : '') + (key.on === false ? ' <span class="badge">已停用</span>' : '') + '</div>' +
              '<div class="meta mono">' + esc(key.masked || key.id) + esc(balInfo) + '</div>' +
            '</div>' +
            '<div class="toolbar">' +
              (!key.active && key.on !== false ? '<button class="chip-button" data-use-key="' + esc(key.id) + '">设为首选</button>' : '') +
              '<button class="chip-button" data-toggle-key="' + esc(key.id) + '" data-key-on="' + (key.on === false ? "1" : "0") + '">' + (key.on === false ? "启用" : "停用") + '</button>' +
              (keys.length > 1 ? '<button class="chip-button" style="color:var(--danger)" data-delete-key="' + esc(key.id) + '">移除</button>' : '') +
            '</div>' +
          '</div>';
        }).join("");

        tools += '<details class="provider-details"><summary>账号 / API Key 切换与订阅临期额度 (' + number(keys.length || 1) + ')</summary>' +
          keyRows +
          '<div class="form-grid" style="padding:10px 0 6px">' +
            '<div class="field"><label>新增备用账号备注</label><input data-key-name placeholder="例如：订阅号 B"></div>' +
            '<div class="field"><label>新 API Key</label><input type="password" data-key-value aria-label="新 API Key" placeholder="sk-..."></div>' +
            '<div class="field"><label>初始额度 (USD, 可选)</label><input type="number" min="0" step="0.01" data-key-quota placeholder="例如 10.00"></div>' +
            '<div class="field"><label>额度到期日 (可选)</label><input type="date" data-key-expires></div>' +
          '</div>' +
          '<button class="ghost-button" data-add-key>添加账号 / Key</button>' +
          '<div style="margin-top:12px;padding-top:10px;border-top:1px dashed var(--border)">' +
            '<div class="meta" style="margin-bottom:6px">调整现有账号/Key 的订阅剩余额度与到期时间（用于临期优先与额度耗尽自动切换）：</div>' +
            '<div class="form-grid" style="padding:4px 0 8px">' +
              '<div class="field"><label>目标账号</label><select data-quota-ref>' +
                (keys.length ? keys.map(function (k) { return '<option value="' + esc(k.id) + '">' + esc((k.name ? k.name + " · " : "") + (k.masked || k.id)) + '</option>'; }).join("") : '<option value="">默认 Key</option>') +
              '</select></div>' +
              '<div class="field"><label>当前剩余额度 (USD, 0=已耗尽)</label><input type="number" min="0" step="0.01" data-quota-usd placeholder="例如 5.00"></div>' +
              '<div class="field"><label>到期日期 (临期优先排序)</label><input type="date" data-quota-until></div>' +
              '<div class="field"><label>周期重置</label><select data-quota-refill><option value="">不自动重置</option><option value="day">每日重置</option><option value="week">每周重置</option><option value="month">每月重置</option></select></div>' +
            '</div>' +
            '<div class="toolbar"><button class="ghost-button" data-save-quota>保存额度与到期日</button><button class="chip-button" data-clear-quota>清除手动额度</button></div>' +
          '</div>' +
        '</details>';
      }

      if (isAPI && models.length) {
        tools += '<details class="provider-details"><summary>模型单价配置（用于按量与任务费用核算）</summary>' +
          customSelect('price-' + provider.id, selectableModels(provider), '选择模型', '') +
          '<div class="form-grid" style="padding:10px 0 8px">' +
            '<div class="field"><label>输入单价 (USD / 1M Tokens)</label><input type="number" min="0" step="any" data-price-input aria-label="输入单价" placeholder="例如 0.15"></div>' +
            '<div class="field"><label>输出单价 (USD / 1M Tokens)</label><input type="number" min="0" step="any" data-price-output aria-label="输出单价" placeholder="例如 0.60"></div>' +
          '</div>' +
          '<button class="ghost-button" data-save-price>保存单价</button>' +
        '</details>';
      }

      var modelTest = store.modelTests[provider.id];
      var testModels = selectableModels(provider);
      if (isAPI && !provider.off && testModels.length) {
        tools += '<details class="provider-details"' + (modelTest ? ' open' : '') + '><summary>测试模型</summary>' +
          customSelect('test-' + provider.id, testModels, '选择模型', modelTest && modelTest.model) +
          '<p class="meta" style="margin:8px 0">通过本机网关发起真实流式短请求，检测端到端可用性、首字延迟与响应速度。</p>' +
          '<button class="ghost-button" data-test-model' + (modelTest && modelTest.busy ? ' disabled' : '') + '>运行测试</button>' +
          (modelTest ? '<p class="' + (modelTest.ok ? 'meta' : 'provider-check-error') + '" style="margin-top:8px" role="status">' + esc(modelTest.message) + '</p>' : '') +
          (modelTest && modelTest.extra ? '<p class="meta mono" style="margin:4px 0 0">' + esc(modelTest.extra) + '</p>' : '') +
        '</details>';
      }

      var apiKinds = [];
      if (provider.chat) apiKinds.push("Chat");
      if (provider.responses) apiKinds.push("Responses");
      if (provider.anthropic) apiKinds.push("Anthropic");
      if (provider.gemini) apiKinds.push("Gemini");
      if (!apiKinds.length) apiKinds.push("自定义");

      var service = esc(provider.id);
      var check = store.probes[provider.id];
      var detail = check && check.error ? '<p class="provider-check-error" role="status">' + esc(check.error) + '</p>' : '';

      var actions = '<button class="ghost-button" data-provider-action="probe" data-provider-id="' + service + '">检测目录</button>';
      if (isAPI) {
        actions += '<button class="ghost-button" data-provider-action="toggle" data-provider-id="' + service + '">' + (provider.off ? '启用服务' : '停用服务') + '</button>';
        actions += '<button class="ghost-button" data-provider-action="edit" data-provider-id="' + service + '">编辑</button>';
        actions += '<button class="danger-button" data-provider-action="delete" data-provider-id="' + service + '">删除</button>';
      }

      return '<article class="provider-card ' + (provider.off ? 'disabled' : '') + '" data-service="' + service + '">' +
        '<div class="provider-top">' +
          '<div>' +
            '<div class="provider-name"><span>' + esc(first(provider.name, provider.id)) + '</span>' +
              '<span class="badge ' + (isPlan ? 'ok' : 'warn') + '">' + (isPlan ? '订阅额度' : '按量计费') + '</span>' +
            '</div>' +
            '<div class="provider-host">' + esc(hostOf(provider)) + '</div>' +
          '</div>' +
          '<span class="badge ' + av.cls + '">' + esc(av.label) + '</span>' +
        '</div>' +
        detail +
        (liveQuotaLine ? '<div class="callout" style="padding:9px 12px"><p>实时配额 / 钱包余额：<b class="accent-text mono">' + esc(liveQuotaLine) + '</b></p></div>' : '') +
        '<div class="provider-metrics">' +
          '<div class="metric"><b>' + number(models.length) + '</b><span>' + (check && !check.error ? '模型' : '已发现模型') + '</span></div>' +
          '<div class="metric"><b>' + number(accounts.length || keys.length || 1) + '</b><span>账号 / Key</span></div>' +
          '<div class="metric"><b>' + esc(apiKinds[0]) + '</b><span>协议</span></div>' +
          '<div class="metric"><b title="' + esc(providerActiveKeyLabel(provider)) + '">' + esc(providerActiveKeyLabel(provider).slice(0, 10)) + '</b><span>当前首选</span></div>' +
        '</div>' +
        '<div class="provider-actions">' + actions + '</div>' +
        tools +
      '</article>';
    }).join("");

    var draft = store.providerDraft;
    var form = '<section class="panel provider-editor"><div class="panel-head"><div class="panel-title"><h2>' + (draft.editing ? "编辑模型服务" : "添加模型服务 / 订阅账号池") + '</h2><span>支持 OpenAI Chat / Responses、Anthropic、Gemini 与 sub2api 中转服务</span></div>' +
      '<div class="toolbar"><span class="meta">' + (draft.editing ? "API Key 留空则保留原值" : "保存后自动探测模型目录与 /v1 路径") + '</span></div></div>' +
      '<div class="form-grid-3">' +
        '<div class="field"><label>服务名称</label><input id="provider-name" value="' + esc(draft.name) + '" placeholder="例如 Flash-L"></div>' +
        '<div class="field"><label>接口协议</label><select id="provider-protocol">' +
          '<option value="chat" ' + (draft.protocol === "chat" ? "selected" : "") + '>OpenAI Chat (/v1/chat/completions)</option>' +
          '<option value="responses" ' + (draft.protocol === "responses" ? "selected" : "") + '>OpenAI Responses (/v1/responses)</option>' +
          '<option value="anthropic" ' + (draft.protocol === "anthropic" ? "selected" : "") + '>Anthropic (/v1/messages)</option>' +
          '<option value="gemini" ' + (draft.protocol === "gemini" ? "selected" : "") + '>Gemini</option>' +
        '</select></div>' +
        '<div class="field"><label for="provider-billing">计费方式</label><select id="provider-billing">' +
          '<option value="payg" ' + (draft.billing !== "plan" ? "selected" : "") + '>按量计费 (受每日/任务预算管控，最后兜底)</option>' +
          '<option value="plan" ' + (draft.billing === "plan" ? "selected" : "") + '>订阅额度 (优先消耗，支持临期排序)</option>' +
        '</select></div>' +
        '<div class="field" style="grid-column: span 2"><label>Base URL</label><input id="provider-base" value="' + esc(draft.baseURL) + '" placeholder="https://api.openai.com/v1"></div>' +
        '<div class="field"><label>API Key</label><input id="provider-key" type="password" value="' + esc(draft.apiKey) + '" placeholder="' + (draft.editing ? "留空保留当前 Key" : "sk-...") + '"></div>' +
        '<div class="field"><label>输入单价 (USD/1M, 可选)</label><input id="provider-in-price" type="number" min="0" step="any" value="' + esc(draft.inputPrice || "") + '" placeholder="例如 0.15"></div>' +
        '<div class="field"><label>输出单价 (USD/1M, 可选)</label><input id="provider-out-price" type="number" min="0" step="any" value="' + esc(draft.outputPrice || "") + '" placeholder="例如 0.60"></div>' +
        '<div class="field"><label>订阅初始额度 / 到期日 (可选)</label><div style="display:grid;grid-template-columns:1fr 1fr;gap:6px"><input id="provider-quota-usd" type="number" min="0" step="0.01" value="' + esc(draft.quotaUSD || "") + '" placeholder="额度 USD"><input id="provider-expires" type="date" value="' + esc(draft.expiresUntil || "") + '"></div></div>' +
        '<div class="field full"><label>手动补充模型 ID（逗号分隔，可选；默认自动从 /v1/models 读取）</label><input id="provider-models" value="' + esc(draft.models || "") + '" placeholder="例如 deepseek-v4.1-flash"></div>' +
        '<div class="field full"><div class="toolbar"><button class="primary-button" data-action="save-provider">' + (draft.editing ? "保存修改并读取模型" : "保存并读取模型") + '</button>' +
          (draft.editing ? '<button class="ghost-button" data-action="cancel-provider-edit">取消编辑</button>' : "") +
        '</div></div>' +
      '</div></section>';

    var oauthFlow = store.oauthSignIn;
    var oauthStatusBox = "";
    if (oauthFlow) {
      var stText = oauthFlow.state === "done"
        ? ("登录成功：" + esc(first(oauthFlow.user, "ChatGPT 订阅账号")) + (oauthFlow.plan ? " (" + esc(oauthFlow.plan) + ")" : ""))
        : oauthFlow.state === "failed"
          ? ("登录失败：" + esc(first(oauthFlow.error, "未知错误")))
          : oauthFlow.state === "canceled"
            ? "已取消本次登录"
            : "已打开浏览器登录页，请在浏览器中完成 ChatGPT 账号登录，本页面将自动检测完成…";
      var callCls = oauthFlow.state === "failed" ? "danger" : (oauthFlow.state === "done" ? "" : "warn");
      oauthStatusBox = '<div class="callout ' + callCls + '" style="margin-top:12px">' +
        '<strong>' + stText + '</strong>' +
        (oauthFlow.callbackBlocked ? '<p>本机回调端口被占用（' + esc(oauthFlow.callbackBlocked) + '），完成浏览器登录后，请把浏览器最终跳转的 localhost 地址粘贴到下方完成绑定。</p>' : '') +
        (oauthFlow.state === "waiting" ? (
          '<div class="toolbar" style="margin-top:8px">' +
            (oauthFlow.url ? '<button class="ghost-button" data-copy-cmd="' + esc(oauthFlow.url) + '">复制登录链接</button>' : '') +
            '<button class="danger-button" data-oauth-cancel="' + esc(oauthFlow.id) + '">取消登录</button>' +
          '</div>' +
          (oauthFlow.pasteCallback ? (
            '<div style="display:flex;gap:8px;margin-top:8px;align-items:center">' +
              '<input id="oauth-callback-url" class="mono" style="flex:1;border:1px solid var(--border-strong);background:var(--panel);border-radius:6px;padding:5px 9px;font-size:12px" placeholder="若浏览器未自动跳回，可粘贴回调完整 URL (http://localhost:...)">' +
              '<button class="ghost-button" data-oauth-callback="' + esc(oauthFlow.id) + '">提交回调</button>' +
            '</div>'
          ) : '')
        ) : '') +
      '</div>';
    }

    var oauthCard = '<section class="panel section-gap" style="margin-top:0;margin-bottom:14px">' +
      '<div class="panel-head"><div class="panel-title"><h2>官方订阅账号登录（浏览器 OAuth）</h2><span>无需手动找 API Key，直接跳转浏览器登录 ChatGPT Plus / Pro 订阅账号（支持添加多个账号自动切换与临期优先）</span></div></div>' +
      '<div class="panel-pad">' +
        '<div class="toolbar">' +
          '<button class="primary-button" data-oauth-signin="codex"' + (store.oauthBusy ? ' disabled' : '') + '>' + (store.oauthBusy ? '正在启动登录…' : '浏览器登录 ChatGPT 订阅账号') + '</button>' +
          '<button class="ghost-button" data-oauth-signin="claude"' + (store.oauthBusy ? ' disabled' : '') + '>登录 Claude 订阅</button>' +
          '<button class="ghost-button" data-oauth-signin="gemini"' + (store.oauthBusy ? ' disabled' : '') + '>登录 Gemini 订阅</button>' +
        '</div>' +
        oauthStatusBox +
      '</div>' +
    '</section>';

    return pageHead(
      "资源池与可用性",
      "模型服务",
      "管理官方 OAuth 订阅账号与自定义 API 服务，查看服务可用性、切换首选账号，并配置临期订阅额度与模型单价。",
      '<input class="search" id="provider-search" placeholder="搜索服务名称或域名" value="' + esc(store.providerSearch) + '">' +
      '<button class="ghost-button" data-action="probe-all"' + (store.probingAll ? ' disabled' : '') + '>' + (store.probingAll ? '正在巡检…' : '一键检测全部') + '</button>' +
      '<button class="ghost-button" data-action="refresh">刷新列表</button>'
    ) +
    oauthCard +
    form +
    '<div class="panel section-gap"><div class="panel-head"><div class="panel-title"><h2>已配置服务池</h2><span>' + number(filtered.length) + ' / ' + number(providers.length) + '</span></div><span class="meta">凭据与余额估算仅保存在本机 ModelFuse 数据目录</span></div>' +
      '<div class="provider-grid">' + (cards || empty("没有匹配的服务", "请先在上方添加一个订阅或按量模型服务。")) + '</div>' +
    '</div>';
  }

  function renderRouting() {
    var routing = store.routing || {};
    var budget = routing.budgetState || {};
    var tasks = Array.isArray(store.tasks) ? store.tasks : [];
    var groups = Array.isArray(store.groups) ? store.groups : [];
    var provMap = {};
    (providersOrEmpty().providers || []).forEach(function (p) { provMap[p.id] = p; });

    var group = groups.find(function (item) { return item.id === store.groupEdit; });
    var members = store.groupDraftMembers ? store.groupDraftMembers.slice() : (((group && group.members) || []).slice());

    var allModels = (providersOrEmpty().providers || []).filter(function (p) { return !p.off; }).flatMap(function (p) {
      return selectableModels(p).map(function (m) { return p.id + "/" + m.value; });
    });
    var unionModels = Array.from(new Set(members.concat(allModels)));

    var options = unionModels.map(function (model) {
      var pid = model.split("/")[0];
      var p = provMap[pid];
      var tag = p ? (isPlanProvider(p) ? " [订阅]" : " [按量]") : "";
      return '<label class="model-choice"><input type="checkbox" name="group-member" value="' + esc(model) + '"' + (members.includes(model) ? ' checked' : '') + '><span>' + esc(model + tag) + '</span></label>';
    }).join("");

    var primary = customSelect('group-primary', [{ value: '', label: '按勾选列表顺序' }].concat(unionModels.map(function (id) { return { value: id, label: id }; })), '', members[0] || '');

    var groupRows = groups.map(function (item) {
      var orderedMembers = (item.members || []).slice();
      if (routing.enabled && (routing.policy === "last" || routing.policy === "off")) {
        orderedMembers.sort(function (a, b) {
          var aPlan = isPlanProvider(provMap[a.split("/")[0]]) ? 0 : 1;
          var bPlan = isPlanProvider(provMap[b.split("/")[0]]) ? 0 : 1;
          return aPlan - bPlan;
        });
      }
      var pills = orderedMembers.map(function (m, idx) {
        var pid = m.split("/")[0];
        var isPlan = isPlanProvider(provMap[pid]);
        var blocked = routing.enabled && routing.policy === "off" && !isPlan;
        return (idx > 0 ? '<span class="meta">→</span>' : '') +
          '<span class="chain-pill ' + (isPlan ? "plan" : "payg") + '"' + (blocked ? ' style="opacity:0.45;text-decoration:line-through"' : '') + '>' +
            (idx === 0 ? "主: " : ("备" + idx + ": ")) + esc(m) + (blocked ? " (已禁按量)" : "") +
          '</span>';
      }).join("");
      return '<div class="route-row">' +
        '<div class="row-main">' +
          '<div><b>' + esc(item.name) + '</b> <span class="mono meta">(group/' + esc(item.id) + ')</span></div>' +
          '<div class="chain-pills">' + pills + '</div>' +
        '</div>' +
        '<div class="toolbar">' +
          '<button class="ghost-button" data-group-edit="' + esc(item.id) + '">编辑</button>' +
          '<button class="danger-button" data-group-delete="' + esc(item.id) + '">删除</button>' +
        '</div>' +
      '</div>';
    }).join("");

    var taskRows = tasks.map(function (task) {
      var limit = (task.limits || [])[0];
      var exhausted = limit && limit.costLimit > 0 && limit.cost >= limit.costLimit - 1e-9;
      var pct = limit && limit.costLimit > 0 ? Math.min(100, (limit.cost / limit.costLimit) * 100) : 0;
      return '<div class="route-row">' +
        '<div class="row-main">' +
          '<div class="row-title"><b>' + esc(task.name) + '</b>' +
            '<span class="badge ' + (exhausted ? "error" : (task.allowPayAsYouGo ? "warn" : "ok")) + '">' +
              (exhausted ? "任务预算已满 · 已停按量" : (task.allowPayAsYouGo ? "允许按量兜底" : "仅限订阅额度")) +
            '</span>' +
          '</div>' +
          '<div class="row-sub">到期: ' + esc(fmtTime(task.expires)) + ' (' + esc(fmtCountdown(task.expires)) + ')</div>' +
          (limit ? '<div class="progress" style="margin-top:6px;max-width:260px"><span class="' + (exhausted ? "danger" : "") + '" style="width:' + pct + '%"></span></div>' : '') +
        '</div>' +
        '<div class="toolbar">' +
          '<span class="mono">' + (limit ? (money(limit.cost) + ' / ' + money(limit.costLimit)) : '仅订阅 ($0)') + '</span>' +
          '<button class="danger-button" data-task-delete="' + esc(task.id) + '">吊销</button>' +
        '</div>' +
      '</div>';
    }).join("");

    var spent = budget.spent || 0;
    var reserved = budget.reserved || 0;
    var limit = budget.limit || routing.budget || 0;
    var spentPct = limit > 0 ? Math.min(100, (spent / limit) * 100) : 0;
    var budgetTripped = limit > 0 && (spent + reserved) >= limit - 1e-9;

    return pageHead(
      "调度中心",
      "路由策略",
      "配置「临期订阅优先 → 其他订阅账号 → 按量服务兜底」三级调度规则，以及每日按量上限与单任务独立费用上限。",
      '<button class="ghost-button" data-action="refresh">刷新状态</button>'
    ) +
    '<div class="callout" style="margin-bottom:16px">' +
      '<strong>三级自动故障切换与额度保护流水线</strong>' +
      '<p>① 优先消耗即将失效的订阅额度（按到期日从近到远排序） → ② 当前订阅额度不足或 429/5xx 故障时自动切换到其他可用订阅账号 → ③ 仅当所有订阅账号全部不可用且未超每日/单任务预算上限时，才使用按量 Provider；预算触顶立即熔断停止按量请求。</p>' +
    '</div>' +

    '<div class="grid two-col">' +
      panel("全局调度策略与每日按量费用上限", '<div class="form-grid">' +
        '<label class="field full model-choice"><input type="checkbox" id="routing-enabled"' + (routing.enabled ? ' checked' : '') + '><span><b>启用智能订阅优先调度</b>（自动把订阅账号排在按量服务之前，并优先消耗临期订阅额度）</span></label>' +
        '<div class="field"><label for="routing-policy">按量 Provider 调度策略</label><select id="routing-policy">' +
          [
            ["last", "订阅全部不可用时才用按量（推荐）"],
            ["normal", "严格按路由组列表顺序"],
            ["off", "完全禁止按量请求（仅用订阅）"]
          ].map(function (option) {
            return '<option value="' + option[0] + '"' + (routing.policy === option[0] ? ' selected' : '') + '>' + option[1] + '</option>';
          }).join('') +
        '</select></div>' +
        '<div class="field"><label for="routing-budget">每日按量费用上限（USD，0 为不限）</label><input id="routing-budget" type="number" min="0" step="0.01" value="' + esc(routing.budget || 0) + '"></div>' +
        '<div class="field full"><div class="toolbar">' +
          '<button class="primary-button" data-action="save-routing">保存策略</button>' +
          '<span class="badge ' + (routing.enabled ? (routing.policy === "off" ? "warn" : "ok") : "") + '">' +
            (routing.enabled
              ? (routing.policy === "off" ? "已生效：仅用订阅（禁止按量）" : (routing.policy === "last" ? "已生效：订阅优先，按量兜底" : "已生效：按路由组顺序"))
              : "未启用智能订阅优先（当前按路由组原始顺序）") +
          '</span>' +
        '</div></div>' +
      '</div>', "Simple routing") +

      panel("今日按量预算护栏状态", '<div class="panel-pad">' +
        '<div class="kpi-line"><b class="' + (budgetTripped ? 'rose-text' : 'accent-text') + '">' + money(spent) + '</b><span>' + (limit > 0 ? ('每日上限 ' + money(limit)) : '未设每日上限') + '</span></div>' +
        '<div class="progress" style="margin:12px 0 10px"><span class="' + (budgetTripped ? 'danger' : '') + '" style="width:' + spentPct + '%"></span></div>' +
        '<p class="meta">并发预留中：' + money(reserved) + (limit > 0 ? (' · 剩余可用：' + money(Math.max(0, limit - spent - reserved))) : '') + '</p>' +
        (budget.reset ? '<p class="meta">下次预算重置：' + esc(fmtTime(budget.reset)) + '</p>' : '') +
        (budgetTripped ? '<div class="callout danger" style="margin-top:10px"><strong>已触发每日预算上限</strong><p>新的按量请求将在访问上游前自动拦截（HTTP 429），不会继续产生按量账单。</p></div>' : '') +
      '</div>', "Guardrail") +
    '</div>' +

    '<div class="grid two-col section-gap">' +
      panel("多服务主备路由组（主模型失败后自动切换）", '<div class="panel-pad">' +
        (groupRows ? '<div style="margin-bottom:14px">' + groupRows + '</div>' : '') +
        '<div class="field"><label for="group-name">' + (group ? ('正在编辑路由组：' + esc(group.name)) : '新建路由组名称') + '</label><input id="group-name" value="' + esc((group && group.name) || '') + '" placeholder="例如：主力与按量兜底池"></div>' +
        '<div class="meta" style="margin-top:10px">勾选参与自动故障切换的模型（至少 2 个，可跨订阅与按量服务）：</div>' +
        '<div class="model-choices">' + (options || '<span class="meta">请先在「模型服务」添加模型</span>') + '</div>' +
        '<div class="field" style="margin-bottom:12px"><label>首选主模型（启用订阅优先时，可用订阅仍优先于按量）</label>' + primary + '</div>' +
        '<div class="toolbar"><button class="primary-button" id="save-group">保存路由组</button>' +
          (group ? '<button class="ghost-button" id="cancel-group-edit">取消编辑</button>' : '') +
        '</div>' +
      '</div>', number(groups.length) + " 个路由组") +

      panel("单个任务费用上限（签发短期网关密钥）", '<div class="panel-pad">' +
        (taskRows ? '<div style="margin-bottom:14px">' + taskRows + '</div>' : '') +
        '<div class="form-grid" style="padding:0 0 12px">' +
          '<div class="field"><label for="task-name">任务名称</label><input id="task-name" placeholder="例如：夜间批量评测"></div>' +
          '<div class="field"><label for="task-hours">密钥有效期（小时）</label><input id="task-hours" type="number" min="1" max="720" value="4"></div>' +
          '<label class="field full model-choice"><input id="task-payg" type="checkbox"><span>允许在订阅不可用时使用按量模型（需设置正数任务预算上限）</span></label>' +
          '<div class="field full"><label for="task-cost">单个任务按量费用上限（USD，达到后自动停止该任务的按量请求）</label><input id="task-cost" type="number" min="0.01" step="0.01" placeholder="例如 0.50"></div>' +
        '</div>' +
        '<button class="primary-button" id="create-task">生成任务 Key</button>' +
        (store.taskKey ? '<div class="task-key-reveal">' +
          '<div><strong style="color:var(--ok)">任务短期密钥已签发（仅本次显示完整明文）</strong></div>' +
          '<div class="field"><label for="task-key">将此 Key 作为 Agent 或脚本请求的 Bearer API Key：</label><input readonly id="task-key" class="mono" value="' + esc(store.taskKey) + '"></div>' +
          '<div class="toolbar">' +
            '<button class="ghost-button" data-copy-cmd="' + esc(store.taskKey) + '">复制任务 Key</button>' +
            '<button class="ghost-button" data-test-task-key="' + esc(store.taskKey) + '">带入演练台测试</button>' +
          '</div>' +
        '</div>' : '') +
      '</div>', number(tasks.length) + " 个活动任务") +
    '</div>';
  }

  function renderUsage() {
    var routing = store.routing || {};
    var summary = routing.summary || {};
    var budget = routing.budgetState || {};
    var perf = summary.performance || {};
    var quotas = Array.isArray(store.quotas) ? store.quotas : [];

    function costPanel(title, subtitle, entries, emptyHint) {
      var rows = (entries || []).map(function (line) {
        return '<div class="route-row">' +
          '<div class="row-main"><div style="font-weight:600">' + esc(line.name) + '</div>' +
            '<div class="meta">' + number(line.calls || 0) + ' 次请求' + (line.tokens ? (' · ' + number(line.tokens) + ' tokens') : '') + '</div>' +
          '</div>' +
          '<b class="mono ' + (line.cost > 0 ? "amber-text" : "") + '">' + money(line.cost) + '</b>' +
        '</div>';
      }).join("");
      return panel(title, '<div class="panel-pad">' + (rows || '<div class="meta">' + esc(emptyHint) + '</div>') + '</div>', subtitle);
    }

    var quotaRows = quotas.map(function (q) {
      var winText = (q.windows || []).map(function (w) {
        return (w.name || "额度窗口") + ": 已用 " + Math.round(Number(w.used || 0)) + "% (" + fmtCountdown(w.resetsAt) + ")";
      }).join(" · ");
      var splitText = (q.balanceSplit || []).map(function (s) {
        return s.text + (s.expires ? (" 到期 " + fmtTime(s.expires)) : "");
      }).join(" | ");
      return '<div class="route-row">' +
        '<div class="row-main">' +
          '<div style="font-weight:600">' + esc(first(q.name, q.provider)) + (q.user ? ' · <span class="mono">' + esc(q.user) + '</span>' : '') + '</div>' +
          '<div class="meta">' + esc([q.plan, winText, splitText, q.error].filter(Boolean).join(" · ") || "实时账户状态") + '</div>' +
        '</div>' +
        '<b class="mono accent-text">' + esc(first(q.balance, (q.windows && q.windows.length ? "窗口配额" : "—"))) + '</b>' +
      '</div>';
    }).join("");

    var unpricedAlert = perf.unpricedCalls > 0
      ? '<div class="callout warn" style="margin-bottom:16px"><strong>提示：今日有 ' + number(perf.unpricedCalls) + ' 次请求尚未配置模型单价</strong><p>自定义中转模型（如 deepseek-v4.1-flash）若未匹配内置价格表，可在「模型服务 → 模型单价配置」填写每百万 Token 输入/输出价格，即可精确计入今日费用、账号费用与任务预算。</p></div>'
      : '';

    var routesForUsage = store.trace && Array.isArray(store.trace.routes) ? store.trace.routes : [];
    var usageCtxCache = globalContextAndCacheStats(routesForUsage);
    var usageLP = usageCtxCache.latestPrompt;

    return pageHead(
      "数据面板",
      "今日费用、任务/账号账单与流式性能",
      "实时汇总今日总费用、任务费用、账号/Key 费用，以及首字等待时间 (TTFT)、输出速度、上下文窗口与缓存命中率。",
      '<button class="primary-button" data-action="refresh">刷新统计</button>'
    ) +
    unpricedAlert +
    '<div class="stats-grid">' +
      stat("今日总费用", money(summary.today), "按量预算已用 " + money(budget.spent) + (budget.limit > 0 ? (" / " + money(budget.limit)) : ""), "amber-text") +
      stat("Prompt 缓存命中率", usageCtxCache.cacheRate !== null ? (usageCtxCache.cacheRate + "%") : "—", usageCtxCache.cacheTotal > 0 ? ("命中 " + fmtTokens(usageCtxCache.cacheRead) + " / " + fmtTokens(usageCtxCache.cacheTotal) + " tokens") : "暂无缓存样本", usageCtxCache.cacheRate !== null && usageCtxCache.cacheRate >= 50 ? "accent-text" : "") +
      stat("最近上下文窗口", usageLP ? (fmtTokens(usageLP.tokens) + " / " + fmtTokens(usageLP.window)) : "—", usageLP ? ("占比 " + usageLP.pct + "% · " + number(usageLP.turns) + " 轮") : "暂无上下文记录", usageLP && usageLP.pct >= 80 ? "rose-text" : "") +
      stat("首字 / 速度 / 断流", (perf.ttftMs > 0 ? number(perf.ttftMs) + " ms" : "—") + " · " + (perf.outputTps > 0 ? number(perf.outputTps) + " t/s" : "—"), "失败 " + number(perf.failed) + " 次 · 断流 " + number(perf.interrupted) + " 次", perf.interrupted > 0 ? "rose-text" : "") +
    '</div>' +

    '<div class="grid three-col section-gap">' +
      costPanel("按模型服务费用", number((summary.providers || []).length) + " 个服务", summary.providers, "今日暂无服务调用记录") +
      costPanel("按账号 / Key 费用", number((summary.accounts || []).length) + " 个账号", summary.accounts, "今日暂无账号计费记录") +
      costPanel("按后台任务费用", number((summary.tasks || []).length) + " 个任务", summary.tasks, "使用任务短期 Key 发起请求后在此按任务归集费用") +
    '</div>' +

    '<div class="section-gap">' +
      panel("订阅配额与实时账号余额 (/api/usage/quotas)", '<div class="panel-pad">' + (quotaRows || '<div class="meta">暂无实时配额卡片（添加支持 /v1/usage 的服务或配置手动订阅额度后自动展示）。</div>') + '</div>', number(quotas.length) + " 张卡片") +
    '</div>';
  }

  function renderGateway() {
    var gateway = providersOrEmpty().gateway || {};
    var routes = store.trace && Array.isArray(store.trace.routes) ? store.trace.routes : [];
    var providers = (providersOrEmpty().providers || []).filter(function (p) { return !p.off; });
    var groups = store.groups || [];

    var targetOptions = groups.map(function (g) {
      return { value: "group/" + g.id, label: "[路由组] " + g.name + " (group/" + g.id + ")" };
    }).concat(providers.flatMap(function (p) {
      return selectableModels(p).map(function (m) {
        return { value: p.id + "/" + m.value, label: "[" + (isPlanProvider(p) ? "订阅" : "按量") + "] " + p.id + "/" + m.value };
      });
    }));

    var pg = store.playground;
    var chosenTarget = targetOptions.find(function (t) { return t.value === pg.model; }) || targetOptions[0] || { value: "" };
    var simAgents = [
      { value: "vscode", label: "VS Code (GitHubCopilotChat)" },
      { value: "cursor", label: "Cursor CLI (cursor)" },
      { value: "claude", label: "Claude Code (claude-cli)" },
      { value: "opencode", label: "OpenCode (opencode)" },
      { value: "gemini", label: "Gemini CLI" },
      { value: "qwen", label: "Qwen Code" }
    ];

    var pgRes = pg.result;
    var pgFeedback = pgRes
      ? '<div class="callout ' + (pgRes.ok ? "" : "danger") + '" style="margin-top:12px">' +
          '<strong>' + (pgRes.ok ? ("网关流式响应成功 · 实际命中 " + esc(first(pgRes.served, chosenTarget.value))) : ("请求被拦截或失败")) + '</strong>' +
          '<p>' + (pgRes.ok
            ? ("首字等待 " + number(pgRes.ttftMs) + " ms · 总耗时 " + number(pgRes.ms) + " ms" + (pgRes.outputTps > 0 ? (" · 流式速率 " + number(pgRes.outputTps) + " tok/s") : "") + " · 模型回复：「" + esc(pgRes.reply) + "」")
            : esc(pgRes.error)) +
          '</p>' +
        '</div>'
      : '';

    var traceCards = routes.slice(-20).reverse().map(renderTraceCard).join("");

    return pageHead(
      "运行状态与切换归因",
      "网关",
      "查看本机网关运行状态、在线模拟非 Codex/Antigravity 智能体请求，并逐条审查每次请求失败、自动切换、临期优先与预算熔断的详细原因。",
      '<button class="' + (gateway.paused ? "primary-button" : "danger-button") + '" data-action="toggle-gateway">' + (gateway.paused ? "恢复网关" : "暂停网关") + '</button>' +
      '<button class="ghost-button" data-action="refresh">刷新追踪</button>'
    ) +
    '<div class="grid two-col">' +
      panel("在线路由与故障演练台", '<div class="form-grid">' +
        '<div class="field"><label>模拟发起智能体（排除 Codex / Antigravity）</label>' + customSelect("pg-agent", simAgents, "选择智能体", pg.agent) + '</div>' +
        '<div class="field"><label>目标模型或路由组</label>' + customSelect("pg-model", targetOptions, "请先配置模型服务", chosenTarget.value) + '</div>' +
        '<div class="field full"><label>可选：任务短期密钥（留空使用所选 Agent 令牌；填入可验证单任务预算上限）</label><input id="pg-task-key" class="mono" value="' + esc(pg.taskKey) + '" placeholder="留空默认使用 Agent 凭证，或粘贴任务 Key"></div>' +
        '<div class="field full"><label>测试提示词</label><input id="pg-prompt" value="' + esc(pg.prompt) + '"></div>' +
        '<div class="field full"><div class="toolbar"><button class="primary-button" id="run-playground"' + (pg.busy || !chosenTarget.value ? ' disabled' : '') + '>' + (pg.busy ? '正在流式请求网关…' : '发送真实网关请求') + '</button></div>' + pgFeedback + '</div>' +
      '</div>', "Live tester") +

      panel("本机网关状态", '<div class="panel-pad">' +
        '<div class="kpi-line"><b class="' + (gateway.running ? "accent-text" : "rose-text") + '">' + (gateway.running ? "运行中" : (gateway.paused ? "已暂停" : "未运行")) + '</b><span>PID ' + esc(first(gateway.pid, "—")) + '</span></div>' +
        '<div class="small-grid" style="margin-top:14px">' +
          '<div class="mini-card"><div class="label">网关监听地址</div><div class="value inline-code">' + esc(first(gateway.url, "http://127.0.0.1:3435")) + '</div></div>' +
          '<div class="mini-card"><div class="label">可路由模型总数</div><div class="value mono">' + number(gateway.models) + '</div></div>' +
          '<div class="mini-card"><div class="label">进行中并发请求</div><div class="value mono">' + number((gateway.calls || []).length) + '</div></div>' +
          '<div class="mini-card"><div class="label">已记录路由追踪</div><div class="value mono">' + number(routes.length) + '</div></div>' +
        '</div>' +
        '<div class="callout" style="margin-top:14px"><strong>OpenAI / Anthropic 兼容入口</strong><p>Chat: <span class="inline-code">' + esc(first(gateway.url, "http://127.0.0.1:3435")) + '/v1/chat/completions</span><br>Anthropic: <span class="inline-code">' + esc(first(gateway.url, "http://127.0.0.1:3435")) + '/v1/messages</span></p></div>' +
      '</div>', gateway.mine ? "当前进程承载" : "独立网关") +
    '</div>' +

    '<div class="section-gap">' +
      panel("每次请求失败与自动切换原因时间线", '<div class="trace-list">' + (traceCards || empty("暂无路由记录", "使用上方演练台或外部 Agent 发送请求后，这里会详细解释候选排序、失败原因、回退跳转、首字延迟与输出速度。")) + '</div>', "最近 " + number(Math.min(20, routes.length)) + " 条实时 Trace", "panel-clip") +
    '</div>';
  }

  function renderSettings() {
    var settings = stateOrEmpty().settings || {};
    var gw = providersOrEmpty().gateway || {};
    return pageHead("系统偏好", "设置", "查看 ModelFuse 当前隔离运行环境、网关地址与数据目录边界。", '<button class="primary-button" data-action="refresh">读取最新状态</button>') +
      '<div class="grid two-equal">' +
        panel("运行环境", '<div class="form-grid">' +
          '<div class="field"><label>本机网关地址</label><input readonly class="mono" value="' + esc(first(gw.url, "http://127.0.0.1:3435")) + '"></div>' +
          '<div class="field"><label>界面语言</label><input readonly value="' + esc(first(settings.language, "简体中文 (zh-CN)")) + '"></div>' +
          '<div class="field full"><label>ModelFuse 独立数据目录</label><input readonly class="mono" value="' + esc(first(settings.dir, "ModelFuse 独立配置与凭据目录")) + '"></div>' +
        '</div>', "Runtime") +
        panel("隔离与安全边界说明", '<div class="panel-pad">' +
          '<div class="callout"><strong>零侵入本地环境隔离</strong><p>ModelFuse 使用独立的配置目录、缓存目录、网关端口（默认 3435）与进程隔离的 Agent 启动配置目录（agent-profiles/），不会改写您电脑上正在使用的原版 Codex、Antigravity 或 ModelFuse 配置文件。</p></div>' +
          '<div class="meta" style="margin-top:14px">ModelFuse Desktop</div>' +
        '</div>', "Isolation") +
      '</div>';
  }

  function renderPage() {
    if (store.errors.length) return '<div class="error-box">' + store.errors.map(esc).join("<br>") + '</div>';
    if (store.page === "agents") return renderAgents();
    if (store.page === "providers") return renderProviders();
    if (store.page === "routing") return renderRouting();
    if (store.page === "usage") return renderUsage();
    if (store.page === "gateway") return renderGateway();
    if (store.page === "settings") return renderSettings();
    return renderOverview();
  }

  function renderTrayPanel() {
    var gw = providersOrEmpty().gateway || {};
    var routing = store.routing || {};
    var budget = routing.budgetState || {};
    var summary = routing.summary || {};
    var perf = summary.performance || {};
    var providers = providersOrEmpty().providers || [];
    var spent = typeof budget.spent === "number" ? budget.spent : (summary.today || 0);
    var limit = budget.limit || routing.budget || 0;
    var spentPct = limit > 0 ? Math.min(100, (spent / limit) * 100) : 0;
    var logoSvg = '<svg viewBox="0 0 16 16" fill="none"><path d="M3 11h2.6L8.8 8" stroke="currentColor" stroke-opacity="0.72" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/><path d="M3 5h2.6L8.8 8H13" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/><circle cx="8.8" cy="8" r="1.9" fill="#3b82f6"/><circle cx="8.8" cy="8" r="0.75" fill="#ffffff"/></svg>';

    var oauthSections = [];
    providers.filter(function (p) { return !!p.account; }).forEach(function (p) {
      var oauthAgent = first(p.account.agent, p.id);
      var logins = Array.isArray(p.account.logins) && p.account.logins.length
        ? p.account.logins
        : (p.account.user ? [{ user: p.account.user, plan: p.account.plan, active: true, off: false }] : []);
      logins.forEach(function (lg) {
        var q = quotaForAccount(oauthAgent, lg.user);
        oauthSections.push(
          '<div class="tray-acct">' +
            '<div class="tray-acct-top">' +
              '<div class="tray-acct-name" title="' + esc(lg.user) + '">' + esc(lg.user) +
                (lg.plan ? ' <span class="badge info">' + esc(lg.plan) + '</span>' : '') +
              '</div>' +
              '<div class="toolbar">' +
                (lg.active ? '<span class="badge ok">当前主用</span>' : (!lg.off ? '<button class="chip-button" data-oauth-action="switch" data-oauth-agent="' + esc(oauthAgent) + '" data-oauth-user="' + esc(lg.user) + '">设为主用</button>' : '<span class="badge">已停用</span>')) +
              '</div>' +
            '</div>' +
            renderQuotaBars(q, oauthAgent, lg.user) +
          '</div>'
        );
      });
    });

    var paygBalances = (Array.isArray(store.quotas) ? store.quotas : []).filter(function (q) {
      return !q.user && q.balance;
    }).map(function (q) {
      return '<div class="tray-acct" style="display:flex;align-items:center;justify-content:space-between;gap:8px;padding:7px 11px">' +
        '<span style="font-size:12px;font-weight:500">' + esc(first(q.name, q.provider)) + '</span>' +
        '<b class="mono" style="font-size:12px;color:var(--ok)">' + esc(q.balance) + '</b>' +
      '</div>';
    }).join("");

    var trayRoutes = store.trace && Array.isArray(store.trace.routes) ? store.trace.routes : [];
    var trayCC = globalContextAndCacheStats(trayRoutes);
    var trayLP = trayCC.latestPrompt;

    return '<div class="tray-panel">' +
      '<div class="tray-head">' +
        '<div class="tray-brand">' +
          '<div class="brand-mark" style="width:24px;height:24px">' + logoSvg + '</div>' +
          '<div><div class="tray-brand-title">ModelFuse</div><div class="tray-brand-sub"><span class="status-dot ' + (gw.running ? "" : (gw.paused ? "warn" : "off")) + '" style="display:inline-block;margin:0 5px 0 0;vertical-align:middle"></span>' + esc(gw.running ? first(gw.url, "127.0.0.1:3435").replace(/^https?:\/\//, "") : (gw.paused ? "网关已暂停" : "网关未运行")) + '</div></div>' +
        '</div>' +
        '<div class="toolbar">' +
          '<button class="icon-button" data-action="refresh-quotas" title="刷新额度与重置卡">' + navSvg('<path d="M13 8a5 5 0 1 1-1.4-3.5M13 2.5v2.8h-2.8"/>') + '</button>' +
          '<button class="primary-button" style="padding:4px 10px;font-size:12px" data-open-main="">主界面</button>' +
        '</div>' +
      '</div>' +
      '<div class="tray-body">' +
        '<div class="tray-summary">' +
          '<div class="tray-metric"><span>今日按量费用</span><b>' + money(summary.today || spent) + '</b></div>' +
          '<div class="tray-metric"><span>缓存命中率</span><b>' + (trayCC.cacheRate !== null ? trayCC.cacheRate + '%' : '—') + '</b></div>' +
          '<div class="tray-metric"><span>上下文占用</span><b>' + (trayLP ? (trayLP.pct + '%') : '—') + '</b></div>' +
        '</div>' +
        (trayLP ? '<div class="tray-section" style="padding:7px 11px"><div class="quota-bar-head"><span>上下文 ' + esc(fmtTokens(trayLP.tokens)) + '/' + esc(fmtTokens(trayLP.window)) + '</span><b>' + (perf.ttftMs > 0 ? ('首字 ' + number(perf.ttftMs) + 'ms') : (number(trayLP.turns) + ' 轮')) + '</b></div><div class="quota-track" style="margin-top:4px"><div class="quota-fill ' + (trayLP.pct >= 80 ? 'danger' : (trayLP.pct >= 50 ? 'warn' : 'ok')) + '" style="width:' + trayLP.pct + '%"></div></div></div>' : '') +
        (limit > 0 ? '<div class="tray-section" style="padding:8px 11px"><div class="quota-bar-head"><span>每日按量预算</span><b>' + money(spent) + ' / ' + money(limit) + '</b></div><div class="quota-track" style="margin-top:5px"><div class="quota-fill ' + (spentPct >= 90 ? 'danger' : (spentPct >= 70 ? 'warn' : '')) + '" style="width:' + spentPct + '%"></div></div></div>' : '') +
        '<div class="tray-section">' +
          '<div class="tray-section-head"><span>订阅账号额度与重置卡</span><span>' + number(oauthSections.length) + ' 个账号</span></div>' +
          (oauthSections.length ? oauthSections.join("") : '<div class="empty" style="padding:16px">暂未登录订阅账号，点击「主界面 → 模型服务」添加</div>') +
        '</div>' +
        (paygBalances ? '<div class="tray-section"><div class="tray-section-head"><span>按量钱包余额</span></div>' + paygBalances + '</div>' : '') +
      '</div>' +
      '<div class="tray-foot">' +
        '<div class="tray-links">' +
          '<button class="chip-button" data-open-main="providers">模型服务</button>' +
          '<button class="chip-button" data-open-main="routing">路由策略</button>' +
          '<button class="chip-button" data-open-main="usage">账单</button>' +
        '</div>' +
        '<button class="chip-button" data-action="toggle-gateway">' + (gw.paused ? '恢复网关' : '暂停网关') + '</button>' +
      '</div>' +
      '<div class="toast"></div>' +
    '</div>';
  }

  function shell() {
    if (isPanelMode) return renderTrayPanel();
    var meta = PAGE_META[store.page] || PAGE_META.overview;
    var gw = providersOrEmpty().gateway || {};
    var routing = store.routing || {};
    var routesCount = (store.trace && Array.isArray(store.trace.routes)) ? store.trace.routes.length : 0;
    var provCount = ((providersOrEmpty().providers) || []).length;

    var dark = document.documentElement.getAttribute("data-theme") === "dark";
    var logoSvg = '<svg viewBox="0 0 16 16" fill="none"><path d="M3 11h2.6L8.8 8" stroke="currentColor" stroke-opacity="0.72" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/><path d="M3 5h2.6L8.8 8H13" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/><circle cx="8.8" cy="8" r="1.9" fill="#3b82f6"/><circle cx="8.8" cy="8" r="0.75" fill="#ffffff"/></svg>';
    var themeIcon = dark
      ? '<svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"><circle cx="8" cy="8" r="3"/><path d="M8 2v1.2M8 12.8V14M2 8h1.2M12.8 8H14M3.8 3.8l.9.9M11.3 11.3l.9.9M12.2 3.8l-.9.9M4.7 11.3l-.9.9"/></svg>'
      : '<svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M12.8 9.8A5 5 0 0 1 6.2 3.2 5.2 5.2 0 1 0 12.8 9.8Z"/></svg>';

    return '<div class="app-shell">' +
      '<aside class="sidebar">' +
        '<div class="brand"><div class="brand-mark">' + logoSvg + '</div><div><div class="brand-name">ModelFuse</div><div class="brand-sub">本地模型网关</div></div></div>' +
        '<div><nav class="nav">' +
          NAV.map(function (item) {
            var pill = item.id === "providers" && provCount ? '<span class="nav-pill">' + provCount + '</span>'
                     : item.id === "gateway" && routesCount ? '<span class="nav-pill">' + routesCount + '</span>' : '';
            return '<button class="nav-button ' + (store.page === item.id ? "active" : "") + '" data-page="' + item.id + '">' +
              '<span class="nav-button-left"><span class="nav-icon">' + item.icon + '</span><span>' + item.label + '</span></span>' + pill +
            '</button>';
          }).join("") +
        '</nav></div>' +
        '<div class="sidebar-bottom">' +
          '<div class="status-chip">' +
            '<span class="status-dot ' + (gw.running ? "" : (gw.paused ? "warn" : "off")) + '"></span>' +
            '<div class="status-text"><strong>' + (gw.running ? "网关运行中" : (gw.paused ? "网关已暂停" : "网关未运行")) + '</strong><span>' + esc(first(gw.url, "127.0.0.1:3435").replace(/^https?:\/\//, "")) + '</span></div>' +
          '</div>' +
        '</div>' +
      '</aside>' +
      '<section class="workspace">' +
        '<header class="topbar">' +
          '<div class="breadcrumb"><span>ModelFuse</span><span>/</span><b>' + esc(meta[0]) + '</b></div>' +
          '<div class="top-actions">' +
            '<span class="meta mono">' + new Date().toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit", second: "2-digit" }) + '</span>' +
            '<button class="icon-button" data-action="toggle-theme" title="' + (dark ? "切换浅色外观" : "切换深色外观") + '">' + themeIcon + '</button>' +
            '<button class="icon-button" data-action="refresh" title="刷新">' + navSvg('<path d="M13 8a5 5 0 1 1-1.4-3.5M13 2.5v2.8h-2.8"/>') + '</button>' +
          '</div>' +
        '</header>' +
        '<main class="page">' + (store.loading ? '<div class="loading">正在读取网关状态…</div>' : renderPage()) + '</main>' +
      '</section>' +
      '<div class="window-controls" aria-label="窗口控制">' +
        '<button class="window-control" data-window="min" title="最小化">−</button>' +
        '<button class="window-control" data-window="max" title="最大化或还原">□</button>' +
        '<button class="window-control close" data-window="close" title="关闭">×</button>' +
      '</div>' +
      '<div class="toast"></div>' +
    '</div>';
  }

  function updateRouting() {
    var enabled = $("#routing-enabled", root).checked;
    var policy = $("#routing-policy") ? $("#routing-policy").value : "last";
    var budget = $("#routing-budget") ? Number($("#routing-budget").value || 0) : 0;
    return api.post("/api/simple-routing", { enabled: enabled, policy: policy, budget: budget })
      .then(function () { toast("路由策略与每日预算已保存"); return loadData(true); })
      .catch(function (error) { toast(error.message); });
  }

  async function saveRoutingGroup() {
    var name = $("#group-name").value.trim();
    var members = $all("[name='group-member']:checked", root).map(function (input) { return input.value; });
    var primary = $('#group-primary') ? $('#group-primary').value : '';
    if (!name || members.length < 2) { toast("请输入组名并选择至少两个模型"); return; }
    if (primary && !members.includes(primary)) { toast("请先勾选所选的首选主模型"); return; }
    if (primary) members = [primary].concat(members.filter(function (id) { return id !== primary; }));
    try {
      store.groups = await api.post("/api/model-fuse/groups", { id: store.groupEdit || "", name: name, members: members });
      store.groupEdit = "";
      store.groupDraftMembers = null;
      await loadData(true);
      toast("主备路由组已保存");
    } catch (error) { toast(error.message); }
  }

  async function deleteRoutingGroup(id) {
    if (!id) return;
    try {
      store.groups = await api.post("/api/model-fuse/groups/delete/" + encodeURIComponent(id), {});
      if (store.groupEdit === id) {
        store.groupEdit = "";
        store.groupDraftMembers = null;
      }
      await loadData(true);
      toast("路由组已删除");
    } catch (error) { toast(error.message); }
  }

  async function issueTask() {
    var allow = $("#task-payg").checked;
    var cost = Number($("#task-cost").value || 0);
    var hours = Number($("#task-hours").value || 0);
    var name = ($("#task-name").value || "").trim() || "background-task";
    if (!(hours >= 1 && hours <= 720) || (allow && !(cost > 0))) {
      toast(allow ? "开启按量请求时，请填写大于 0 的单任务费用上限" : "请填写 1~720 小时的有效期");
      return;
    }
    try {
      var task = await api.post("/api/simple-routing/task", { name: name, ttlHours: hours, cost: cost, allowPayAsYouGo: allow });
      store.taskKey = task.key || "";
      store.taskKeyName = name;
      await loadData(true);
      toast("任务短期 Key 已签发");
    } catch (error) { toast(error.message); }
  }

  async function deleteTask(id) {
    if (!id) return;
    try {
      await api.post("/api/simple-routing/task/delete/" + encodeURIComponent(id), {});
      await loadData(true);
      toast("任务密钥已吊销");
    } catch (error) { toast(error.message); }
  }

  async function probeProvider(id, button) {
    if (button) button.disabled = true;
    try {
      var result = await api.post("/api/model-fuse/providers/probe/" + encodeURIComponent(id), {});
      store.probes[id] = result;
      if (result.error) render();
      else await loadData(true);
    } catch (error) {
      store.probes[id] = { error: error.message };
      render();
    } finally { if (button) button.disabled = false; }
  }

  async function probeAllProviders() {
    var list = (providersOrEmpty().providers || []).filter(function (p) { return !p.off; });
    if (!list.length) { toast("暂无已启用的模型服务"); return; }
    store.probingAll = true;
    render();
    try {
      await Promise.all(list.map(function (p) {
        return api.post("/api/model-fuse/providers/probe/" + encodeURIComponent(p.id), {})
          .then(function (res) { store.probes[p.id] = res; })
          .catch(function (err) { store.probes[p.id] = { error: err.message }; });
      }));
      await loadData(true);
      toast("已完成全部模型服务可用性检测");
    } finally {
      store.probingAll = false;
      render();
    }
  }

  async function toggleProvider(id) {
    try {
      var res = await api.post("/api/model-fuse/providers/toggle/" + encodeURIComponent(id), {});
      await loadData(true);
      toast(res.off ? "模型服务已停用" : "模型服务已启用");
    } catch (error) { toast(error.message); }
  }

  async function changeService(button) {
    var card = button.closest("[data-service]");
    var id = card.dataset.service;
    var url = "/api/model-fuse/provider-key/";
    var body;
    if (button.hasAttribute("data-add-key")) {
      var key = $("[data-key-value]", card);
      if (!key.value.trim()) { toast("请输入新 API Key"); return; }
      var qInput = $("[data-key-quota]", card);
      var expInput = $("[data-key-expires]", card);
      body = {
        key: key.value.trim(),
        name: ($("[data-key-name]", card).value || "").trim(),
        expiresUntil: expInput ? expInput.value : ""
      };
      if (qInput && qInput.value !== "") body.quotaUSD = Number(qInput.value);
      url += "add/" + encodeURIComponent(id);
    } else if (button.hasAttribute("data-use-key")) {
      body = { ref: button.dataset.useKey };
      url += "use/" + encodeURIComponent(id);
    } else if (button.hasAttribute("data-toggle-key")) {
      body = { ref: button.dataset.toggleKey, on: button.dataset.keyOn === "1" };
      url += "toggle/" + encodeURIComponent(id);
    } else if (button.hasAttribute("data-delete-key")) {
      body = { ref: button.dataset.deleteKey };
      url += "delete/" + encodeURIComponent(id);
    } else if (button.hasAttribute("data-save-quota") || button.hasAttribute("data-clear-quota")) {
      var clear = button.hasAttribute("data-clear-quota");
      var refSel = $("[data-quota-ref]", card);
      var qVal = $("[data-quota-usd]", card);
      var uVal = $("[data-quota-until]", card);
      var rVal = $("[data-quota-refill]", card);
      if (!clear && (!qVal || qVal.value === "")) { toast("请填写当前剩余额度 USD（填 0 表示已耗尽）"); return; }
      body = {
        ref: refSel ? refSel.value : "",
        quotaUSD: clear ? null : Number(qVal.value),
        expiresUntil: clear ? "" : (uVal ? uVal.value : ""),
        refill: clear ? "" : (rVal ? rVal.value : ""),
        clear: clear
      };
      url += "quota/" + encodeURIComponent(id);
    } else {
      var model = button.closest("details").querySelector("[data-custom-select] input");
      var input = $("[data-price-input]", card);
      var output = $("[data-price-output]", card);
      if (!model.value || !input.value || !output.value || !input.checkValidity() || !output.checkValidity()) {
        toast("请选择模型并填写有效单价");
        return;
      }
      body = { model: id + "/" + model.value, input: input.valueAsNumber, output: output.valueAsNumber };
      url = "/api/model-fuse/provider-price";
    }
    button.disabled = true;
    try {
      await api.post(url, body);
      delete store.probes[id];
      delete store.modelTests[id];
      await loadData(true);
      toast("配置已更新");
    } catch (error) { toast(error.message); }
    finally { button.disabled = false; }
  }

  async function testModel(button) {
    var id = button.closest("[data-service]").dataset.service;
    var model = $("[data-custom-select] input", button.closest("details")).value;
    if (!model) return;
    var result = { model: model, busy: true, ok: true, message: "正在等待模型响应…", extra: "" };
    store.modelTests[id] = result;
    render();
    try {
      var reply = await api.post("/api/model-fuse/providers/test-model/" + encodeURIComponent(id), { model: model });
      result.ok = !!reply.ok;
      result.message = reply.ok
        ? ("收到模型响应 · " + (reply.served || model) + " · " + number(reply.ms) + " ms")
        : (reply.error || "没有收到模型响应");
      if (reply.ok && (reply.ttftMs > 0 || reply.reply)) {
        result.extra = [
          reply.ttftMs > 0 ? ("首字 " + number(reply.ttftMs) + " ms") : "",
          reply.outputTps > 0 ? ("速率 " + number(reply.outputTps) + " tok/s") : "",
          reply.reply ? ("内容: " + reply.reply) : ""
        ].filter(Boolean).join(" · ");
      }
      await loadData(true);
    } catch (error) {
      result.ok = false;
      result.message = error.message;
    } finally {
      result.busy = false;
      render();
    }
  }

  async function runPlayground() {
    var agentEl = $("#pg-agent");
    var modelEl = $("#pg-model");
    var keyEl = $("#pg-task-key");
    var promptEl = $("#pg-prompt");
    if (!modelEl || !modelEl.value) { toast("请先选择要测试的模型或路由组"); return; }
    store.playground.agent = agentEl ? agentEl.value : "vscode";
    store.playground.model = modelEl.value;
    store.playground.taskKey = keyEl ? keyEl.value.trim() : "";
    store.playground.prompt = promptEl ? promptEl.value : "";
    store.playground.busy = true;
    store.playground.result = null;
    render();
    try {
      var res = await api.post("/api/model-fuse/test-request", {
        agent: store.playground.agent,
        model: store.playground.model,
        taskKey: store.playground.taskKey,
        prompt: store.playground.prompt
      });
      store.playground.result = res;
      await loadData(true);
    } catch (err) {
      store.playground.result = { ok: false, error: err.message };
    } finally {
      store.playground.busy = false;
      render();
    }
  }

  function toggleGateway() {
    var gateway = providersOrEmpty().gateway || {};
    return api.post("/api/gateway/pause", { on: !gateway.paused })
      .then(async function (result) {
        if (result.error || result.fix) throw new Error(result.error || "网关切换失败，请检查端口占用");
        await loadData(true);
        toast(result.paused ? "本机网关已暂停" : "本机网关已恢复运行");
      })
      .catch(function (error) { toast(error.message); });
  }

  function saveProvider() {
    var name = $("#provider-name");
    var base = $("#provider-base");
    var key = $("#provider-key");
    var protocol = $("#provider-protocol");
    var billing = $("#provider-billing");
    var inPrice = $("#provider-in-price");
    var outPrice = $("#provider-out-price");
    var quotaUSD = $("#provider-quota-usd");
    var expires = $("#provider-expires");
    var manualModels = $("#provider-models");
    if (!name || !base || !key || !protocol) return;

    var parsedModels = manualModels && manualModels.value.trim()
      ? manualModels.value.split(",").map(function (s) { return s.trim(); }).filter(Boolean)
      : [];

    store.providerDraft = {
      id: store.providerDraft.id || "",
      name: name.value,
      baseURL: base.value,
      apiKey: key.value,
      protocol: protocol.value,
      billing: billing ? billing.value : "payg",
      inputPrice: inPrice ? inPrice.value : "",
      outputPrice: outPrice ? outPrice.value : "",
      quotaUSD: quotaUSD ? quotaUSD.value : "",
      expiresUntil: expires ? expires.value : "",
      models: manualModels ? manualModels.value : "",
      editing: !!store.providerDraft.editing
    };

    var payload = {
      id: store.providerDraft.id,
      name: name.value,
      baseURL: base.value,
      apiKey: key.value,
      protocol: protocol.value,
      billing: store.providerDraft.billing
    };
    if (parsedModels.length) {
      payload.models = parsedModels;
    }
    if (inPrice && outPrice && inPrice.value !== "" && outPrice.value !== "") {
      payload.inputPrice = Number(inPrice.value);
      payload.outputPrice = Number(outPrice.value);
    }
    if (quotaUSD && quotaUSD.value !== "") {
      payload.quotaUSD = Number(quotaUSD.value);
    }
    if (expires && expires.value) {
      payload.expiresUntil = expires.value;
    }

    return api.post("/api/model-fuse/providers", payload).then(function (result) {
      store.probes[result.id] = result.catalog;
      delete store.modelTests[result.id];
      store.providerDraft = {
        id: "", name: "", baseURL: "", apiKey: "", protocol: "chat",
        billing: "payg", inputPrice: "", outputPrice: "", quotaUSD: "", expiresUntil: "", models: "", editing: false
      };
      return api.get("/api/usage/quotas?asked=1").catch(function () { return null; }).then(function () {
        return loadData(true);
      }).then(function () {
        toast(result.catalog && result.catalog.error ? "服务商已保存，但模型目录探测返回异常" : ("服务商已保存，发现 " + number(result.catalog && result.catalog.count) + " 个模型"));
      });
    }).catch(function (error) { toast(error.message); });
  }

  function editProvider(id) {
    return api.get("/api/model-fuse/providers/" + encodeURIComponent(id) + "/edit")
      .then(function (provider) {
        store.providerDraft = {
          id: provider.id || id,
          name: provider.name || "",
          baseURL: provider.baseURL || "",
          apiKey: "",
          protocol: provider.protocol || "chat",
          billing: provider.billing || "payg",
          inputPrice: "",
          outputPrice: "",
          quotaUSD: "",
          expiresUntil: "",
          models: Array.isArray(provider.models) ? provider.models.join(",") : "",
          editing: true
        };
        render();
        toast("已载入服务商配置到编辑栏");
      })
      .catch(function (error) { toast(error.message); });
  }

  function deleteProvider(id) {
    if (!id || !window.confirm("确认从 ModelFuse 删除此模型服务吗？")) return;
    return api.post("/api/model-fuse/providers/delete/" + encodeURIComponent(id), {})
      .then(function () {
        delete store.probes[id];
        delete store.modelTests[id];
        toast("模型服务已删除");
        return loadData(true);
      })
      .catch(function (error) { toast(error.message); });
  }

  async function injectAgent() {
    var agent = $("#inject-agent");
    var provider = $("#inject-provider");
    var model = $("#inject-model");
    var account = $("#inject-account");
    if (!agent || !agent.value || !provider || !provider.value || !model || !model.value) return;
    var button = $("[data-action='inject-agent']", root);
    if (button) button.disabled = true;
    try {
      var body = { provider: provider.value, model: model.value };
      if (account && account.value) {
        if (account.value.indexOf("oauth:") === 0) {
          var rest = account.value.slice(6);
          var sep = rest.indexOf(":");
          if (sep > 0) {
            await api.post("/api/model-fuse/oauth/switch", { agent: rest.slice(0, sep), user: rest.slice(sep + 1) });
          }
        } else {
          body.account = account.value;
        }
      }
      var data = await api.post("/api/model-fuse/agents/inject/" + encodeURIComponent(agent.value), body);
      await loadData(true);
      toast(data.detail || "已切换模型与账号配置");
    } catch (error) {
      toast(error.message);
    } finally {
      if (button) button.disabled = false;
    }
  }

  async function launchAgent(id) {
    if (store.agentBusy[id]) return;
    store.agentBusy[id] = true;
    render();
    var message;
    try {
      var data = await api.post("/api/model-fuse/agents/launch/" + encodeURIComponent(id), {});
      message = data.started ? "进程已启动，等待网关请求" : data.detail;
    } catch (error) {
      message = error.message;
    } finally {
      delete store.agentBusy[id];
      render();
      toast(message);
    }
  }

  var oauthPollTimer = null;
  function stopOAuthPoll() {
    if (oauthPollTimer) {
      clearInterval(oauthPollTimer);
      oauthPollTimer = null;
    }
  }
  async function startOAuthSignIn(agentID) {
    if (!agentID || store.oauthBusy) return;
    stopOAuthPoll();
    store.oauthBusy = true;
    render();
    try {
      var st = await api.post("/api/signin", { agent: agentID });
      store.oauthSignIn = st;
      render();
      if (st && st.id && st.state !== "done" && st.state !== "failed" && st.state !== "canceled") {
        oauthPollTimer = setInterval(async function () {
          try {
            var cur = await api.get("/api/signin/" + encodeURIComponent(st.id));
            store.oauthSignIn = cur;
            if (cur.state === "done") {
              stopOAuthPoll();
              await api.get("/api/usage/quotas?asked=1").catch(function () { return null; });
              await loadData(true);
              toast("订阅账号登录成功：" + first(cur.user, agentID));
            } else if (cur.state === "failed" || cur.state === "canceled") {
              stopOAuthPoll();
              render();
              if (cur.error) toast("登录失败：" + cur.error);
            } else {
              render();
            }
          } catch (_) {
            stopOAuthPoll();
          }
        }, 1500);
      } else if (st && st.state === "done") {
        await loadData(true);
        toast("订阅账号登录成功");
      }
    } catch (error) {
      toast(error.message);
    } finally {
      store.oauthBusy = false;
      render();
    }
  }
  async function cancelOAuthSignIn(id) {
    stopOAuthPoll();
    if (id) {
      try { await api.post("/api/signin/" + encodeURIComponent(id) + "/cancel", {}); } catch (_) {}
    }
    store.oauthSignIn = null;
    render();
    toast("已取消登录");
  }
  async function submitOAuthCallback(id) {
    var input = $("#oauth-callback-url");
    var url = input ? input.value.trim() : "";
    if (!id || !url) { toast("请先粘贴浏览器回调完整地址"); return; }
    try {
      await api.post("/api/signin/" + encodeURIComponent(id) + "/callback", { url: url });
      toast("回调已提交，正在完成验证…");
    } catch (error) {
      toast(error.message);
    }
  }
  async function oauthAccountAction(action, agentID, user) {
    if (!action || !agentID || !user) return;
    if (action === "forget" && !window.confirm("确认从 ModelFuse 移除此订阅账号吗？")) return;
    try {
      await api.post("/api/model-fuse/oauth/" + encodeURIComponent(action), { agent: agentID, user: user });
      await loadData(true);
      toast(action === "switch" ? "已切换首选订阅账号" : action === "forget" ? "已移除订阅账号" : "账号状态已更新");
    } catch (error) {
      toast(error.message);
    }
  }

  async function refreshQuotas() {
    toast("正在检测最新额度与重置卡…");
    try {
      await api.post("/api/usage/quotas/refresh", {});
      await api.get("/api/usage/quotas?asked=1").catch(function () { return null; });
      await loadData(true);
      toast("额度与重置卡状态已更新");
    } catch (error) {
      toast(error.message);
    }
  }
  async function spendCodexReset(providerID, user, credit) {
    if (!user) return;
    if (!window.confirm("确认立即消耗账号 " + user + " 的 1 张重置卡，重置当前限流额度窗口吗？")) return;
    try {
      await api.post("/api/usage/codex-reset", { provider: providerID || "codex", user: user, credit: credit || "" });
      await api.post("/api/usage/quotas/refresh", {}).catch(function () { return null; });
      await loadData(true);
      toast("已使用重置卡并刷新额度窗口");
    } catch (error) {
      toast("使用重置卡失败：" + error.message);
    }
  }
  async function toggleCodexAutoReset(user, on) {
    if (!user) return;
    try {
      await api.post("/api/settings/codex-auto-reset", { user: user, on: !!on });
      await loadData(true);
      toast(on ? "已开启自动使用重置卡" : "已关闭自动使用重置卡");
    } catch (error) {
      toast(error.message);
    }
  }
  function openMainWindow(view) {
    var q = view ? ("?view=" + encodeURIComponent(view)) : "";
    api.post("/api/window/main" + q, {}).catch(function () {});
  }
  function fitTrayPanel() {
    if (!isPanelMode) return;
    requestAnimationFrame(function () {
      var panelNode = $(".tray-panel", root);
      if (!panelNode) return;
      var h = Math.max(260, Math.min(640, Math.ceil(panelNode.scrollHeight)));
      api.post("/api/window/fit?h=" + h, {}).catch(function () {});
    });
  }

  function windowAction(action) {
    windowRuntime.then(function (runtime) {
      var win = runtime && runtime.Window;
      if (!win) return;
      if (action === "min" && win.Minimise) win.Minimise();
      if (action === "max" && win.ToggleMaximise) win.ToggleMaximise();
      if (action === "close" && win.Close) win.Close();
    });
  }

  function bind() {
    $all("[data-page]", root).forEach(function (node) {
      node.addEventListener("click", function () { setPage(node.getAttribute("data-page")); });
    });
    $all("[data-window]", root).forEach(function (node) {
      node.addEventListener("click", function () { windowAction(node.getAttribute("data-window")); });
    });
    $all("[data-action='refresh']", root).forEach(function (node) {
      node.addEventListener("click", async function () {
        await api.post("/api/usage/quotas/refresh", {}).catch(function () { return null; });
        await loadData(false);
      });
    });
    $all("[data-action='toggle-theme']", root).forEach(function (node) {
      node.addEventListener("click", function () {
        var next = document.documentElement.getAttribute("data-theme") === "dark" ? "" : "dark";
        if (next) document.documentElement.setAttribute("data-theme", "dark");
        else document.documentElement.removeAttribute("data-theme");
        try { localStorage.setItem("modelfuse-theme", next || "light"); } catch (_) {}
        render();
      });
    });
    $all("[data-action='probe-all']", root).forEach(function (node) {
      node.addEventListener("click", probeAllProviders);
    });
    $all("[data-copy-cmd]", root).forEach(function (node) {
      node.addEventListener("click", function () { copyText(node.getAttribute("data-copy-cmd"), "命令 / 密钥"); });
    });
    $all("[data-quick-pick-agent]", root).forEach(function (node) {
      node.addEventListener("click", function () {
        store.injectAgent = node.getAttribute("data-quick-pick-agent") || "";
        setPage("agents");
      });
    });
    $all("[data-test-task-key]", root).forEach(function (node) {
      node.addEventListener("click", function () {
        store.playground.taskKey = node.getAttribute("data-test-task-key") || "";
        setPage("gateway");
      });
    });

    var search = $("#provider-search");
    if (search) {
      search.addEventListener("input", function () {
        store.providerSearch = search.value;
        render();
        var next = $("#provider-search");
        if (next) {
          next.focus();
          next.setSelectionRange(store.providerSearch.length, store.providerSearch.length);
        }
      });
    }

    var save = $("[data-action='save-routing']", root);
    if (save) save.addEventListener("click", updateRouting);
    var gateway = $("[data-action='toggle-gateway']", root);
    if (gateway) gateway.addEventListener("click", toggleGateway);
    var saveProviderButton = $("[data-action='save-provider']", root);
    if (saveProviderButton) saveProviderButton.addEventListener("click", saveProvider);
    var saveGroup = $("#save-group", root);
    if (saveGroup) saveGroup.addEventListener("click", saveRoutingGroup);
    var cancelGroupEdit = $("#cancel-group-edit", root);
    if (cancelGroupEdit) {
      cancelGroupEdit.addEventListener("click", function () {
        store.groupEdit = "";
        store.groupDraftMembers = null;
        render();
      });
    }

    $all("[data-add-key], [data-use-key], [data-toggle-key], [data-delete-key], [data-save-quota], [data-clear-quota], [data-save-price]", root).forEach(function (button) {
      button.addEventListener("click", function () { changeService(button); });
    });
    $all("[data-test-model]", root).forEach(function (button) {
      button.addEventListener("click", function () { testModel(button); });
    });
    $all("[data-group-edit]", root).forEach(function (button) {
      button.addEventListener("click", function () {
        store.groupEdit = button.dataset.groupEdit;
        store.groupDraftMembers = null;
        render();
      });
    });
    $all("[data-group-delete]", root).forEach(function (button) {
      button.addEventListener("click", function () { deleteRoutingGroup(button.dataset.groupDelete); });
    });
    $all("[data-task-delete]", root).forEach(function (button) {
      button.addEventListener("click", function () { deleteTask(button.dataset.taskDelete); });
    });

    var createTask = $("#create-task", root);
    if (createTask) createTask.addEventListener("click", issueTask);
    var runPg = $("#run-playground", root);
    if (runPg) runPg.addEventListener("click", runPlayground);

    var cancelProviderEdit = $("[data-action='cancel-provider-edit']", root);
    if (cancelProviderEdit) {
      cancelProviderEdit.addEventListener("click", function () {
        store.providerDraft = {
          id: "", name: "", baseURL: "", apiKey: "", protocol: "chat",
          billing: "payg", inputPrice: "", outputPrice: "", quotaUSD: "", expiresUntil: "", models: "", editing: false
        };
        render();
      });
    }

    $all("[data-provider-action]", root).forEach(function (node) {
      node.addEventListener("click", function () {
        var id = node.getAttribute("data-provider-id") || "";
        var act = node.getAttribute("data-provider-action");
        if (act === "edit") editProvider(id);
        if (act === "delete") deleteProvider(id);
        if (act === "probe") probeProvider(id, node);
        if (act === "toggle") toggleProvider(id);
      });
    });

    var injectButton = $("[data-action='inject-agent']", root);
    if (injectButton) injectButton.addEventListener("click", injectAgent);

    $all("[data-custom-trigger]", root).forEach(function (trigger) {
      trigger.addEventListener("click", function (event) {
        event.stopPropagation();
        var wrapper = trigger.closest("[data-custom-select]");
        $all(".custom-select.open", root).forEach(function (node) {
          if (node !== wrapper) {
            node.classList.remove("open");
            var tr = $("[data-custom-trigger]", node);
            if (tr) tr.setAttribute("aria-expanded", "false");
          }
        });
        var open = wrapper.classList.toggle("open");
        trigger.setAttribute("aria-expanded", open ? "true" : "false");
      });
    });

    $all("[data-custom-option]", root).forEach(function (option) {
      option.addEventListener("click", function (event) {
        event.stopPropagation();
        var id = option.getAttribute("data-custom-option");
        var wrapper = option.closest("[data-custom-select]");
        var hidden = $('input[type="hidden"]', wrapper);
        var trigger = $("[data-custom-trigger]", wrapper);
        var val = option.getAttribute("data-value") || "";
        if (hidden) hidden.value = val;
        if (id === "inject-agent") store.injectAgent = val;
        if (id === "inject-provider") {
          store.injectProvider = val;
          store.injectModel = "";
          store.injectAccount = "";
        }
        if (id === "inject-model") store.injectModel = val;
        if (id === "inject-account") store.injectAccount = val;
        if (id === "pg-agent") store.playground.agent = val;
        if (id === "pg-model") store.playground.model = val;
        if (trigger) {
          trigger.querySelector("span").textContent = option.textContent;
          trigger.setAttribute("aria-expanded", "false");
        }
        wrapper.classList.remove("open");
        if (id === "inject-provider" || id === "inject-agent") render();
      });
    });

    root.onclick = function () {
      $all(".custom-select.open", root).forEach(function (node) {
        node.classList.remove("open");
        var trigger = $("[data-custom-trigger]", node);
        if (trigger) trigger.setAttribute("aria-expanded", "false");
      });
    };

    $all("[data-launch]", root).forEach(function (node) {
      node.addEventListener("click", function () { launchAgent(node.dataset.launch); });
    });
    $all("[data-codex-direct]", root).forEach(function (node) {
      node.addEventListener("click", async function () {
        if (store.agentBusy.codex) return;
        store.agentBusy.codex = true;
        render();
        try {
          var payload = {};
          var agentInput = $("#inject-agent");
          var provInput = $("#inject-provider");
          var modelInput = $("#inject-model");
          var acctInput = $("#inject-account");
          if (agentInput && agentInput.value === "codex" && provInput && provInput.value && modelInput && modelInput.value) {
            payload = {
              provider: provInput.value,
              model: modelInput.value,
              account: acctInput ? acctInput.value : ""
            };
          }
          var res = await api.post("/api/model-fuse/agents/connect-codex", payload);
          await loadData(true);
          toast(res.detail || "已直连本机 Codex");
        } catch (error) {
          toast(error.message);
        } finally {
          delete store.agentBusy.codex;
          render();
        }
      });
    });
    $all("[data-codex-restore]", root).forEach(function (node) {
      node.addEventListener("click", async function () {
        if (store.agentBusy.codex) return;
        store.agentBusy.codex = true;
        render();
        try {
          var res = await api.post("/api/model-fuse/agents/restore-codex", {});
          await loadData(true);
          toast(res.detail || "已恢复原 Codex 配置");
        } catch (error) {
          toast(error.message);
        } finally {
          delete store.agentBusy.codex;
          render();
        }
      });
    });
    $all("[data-oauth-signin]", root).forEach(function (node) {
      node.addEventListener("click", function () { startOAuthSignIn(node.getAttribute("data-oauth-signin")); });
    });
    $all("[data-oauth-cancel]", root).forEach(function (node) {
      node.addEventListener("click", function () { cancelOAuthSignIn(node.getAttribute("data-oauth-cancel")); });
    });
    $all("[data-oauth-callback]", root).forEach(function (node) {
      node.addEventListener("click", function () { submitOAuthCallback(node.getAttribute("data-oauth-callback")); });
    });
    $all("[data-oauth-action]", root).forEach(function (node) {
      node.addEventListener("click", function () {
        oauthAccountAction(
          node.getAttribute("data-oauth-action"),
          node.getAttribute("data-oauth-agent"),
          node.getAttribute("data-oauth-user")
        );
      });
    });
    $all("[data-action='refresh-quotas']", root).forEach(function (node) {
      node.addEventListener("click", refreshQuotas);
    });
    $all("[data-codex-reset]", root).forEach(function (node) {
      node.addEventListener("click", function () {
        spendCodexReset(
          node.getAttribute("data-reset-provider"),
          node.getAttribute("data-codex-reset"),
          node.getAttribute("data-reset-credit")
        );
      });
    });
    $all("[data-codex-autoreset]", root).forEach(function (node) {
      node.addEventListener("click", function () {
        toggleCodexAutoReset(
          node.getAttribute("data-codex-autoreset"),
          node.getAttribute("data-autoreset-on") === "1"
        );
      });
    });
    var routingPolicySelect = $("#routing-policy", root);
    if (routingPolicySelect) {
      routingPolicySelect.addEventListener("change", function () {
        var box = $("#routing-enabled", root);
        if (box && (routingPolicySelect.value === "last" || routingPolicySelect.value === "off")) {
          box.checked = true;
        }
      });
    }
    var routingBudgetInput = $("#routing-budget", root);
    if (routingBudgetInput) {
      routingBudgetInput.addEventListener("change", function () {
        var box = $("#routing-enabled", root);
        if (box && Number(routingBudgetInput.value || 0) > 0) {
          box.checked = true;
        }
      });
    }
    $all("[data-open-main]", root).forEach(function (node) {
      node.addEventListener("click", function () {
        openMainWindow(node.getAttribute("data-open-main") || "");
      });
    });
  }

  function render() {
    var toastNode = $(".toast", root);
    root.innerHTML = shell();
    if (toastNode) $(".toast", root).replaceWith(toastNode);
    bind();
    fitTrayPanel();
  }

  var lastFocusRefresh = Date.now();
  var lastQuotaBurst = Date.now();
  function autoRefreshIfVisible(forceQuota) {
    if (document.visibilityState !== "visible" || store.loading) return;
    var now = Date.now();
    if (forceQuota || now - lastQuotaBurst >= 60000) {
      lastQuotaBurst = now;
      api.post("/api/usage/quotas/refresh", {}).catch(function () { return null; }).finally(function () {
        loadData(true);
      });
      return;
    }
    loadData(true);
  }
  store.page = pageFromURL();
  render();
  loadData(false);
  setInterval(function () {
    if (isPanelMode || store.page === "overview" || store.page === "providers" || store.page === "usage" || store.page === "routing" || store.page === "gateway") {
      autoRefreshIfVisible(false);
    }
  }, 15000);
  function onResumeWindow() {
    var now = Date.now();
    if (now - lastFocusRefresh < 5000) return;
    lastFocusRefresh = now;
    autoRefreshIfVisible(true);
  }
  document.addEventListener("visibilitychange", function () {
    if (document.visibilityState === "visible") onResumeWindow();
  });
  window.addEventListener("focus", onResumeWindow);
})();
