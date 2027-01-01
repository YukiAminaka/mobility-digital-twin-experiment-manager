"use strict";
const $ = id => document.getElementById(id);
const labels = {idle: "待機中", starting: "準備中", running: "記録中", stopping: "保存中", error: "エラー"};
const fields = ["frequency", "devices", "interpolation"];
let current, pending = false, generation = 0, pollTimer, message = "";

function indicator(id, text, tone = "") {
  $(id).textContent = text;
  $(id).className = tone;
}

function controls() {
  const ready = current?.canStart && !pending;
  $("start").disabled = !ready || !current.obs.connected || current.obs.recording;
  $("stop").disabled = !current?.canStop || pending;
  for (const key of ["memo", ...fields]) $(key).disabled = !ready;
}

function show(s) {
  current = s;
  indicator("connection", "PC 接続中", "connection good");
  indicator("state", s.state === "idle" && s.experimentId ? "保存完了" : labels[s.state], s.state);
  indicator("unity", s.unityRunning ? "起動中" : "停止中", s.unityRunning ? "good" : "");
  const o = s.obs;
  indicator("obs", o.connected ? "接続済み" : "未接続", o.connected ? "good" : "bad");
  indicator("record", !o.connected ? "不明" : o.paused ? "一時停止" : o.recording ? "録画中" : "停止中",
    o.paused ? "bad" : o.recording ? "good" : "");
  $("experiment").textContent = s.experimentId || "—";
  $("stopText").textContent = s.state === "error" && s.canStop ? "終了を再試行" : "実験終了";
  const t = s.elapsedSeconds;
  $("elapsed").textContent = [Math.floor(t / 3600), Math.floor(t / 60) % 60, t % 60]
    .map(v => String(v).padStart(2, "0")).join(":");
  if (!s.canStart) {
    $("memo").value = s.memo;
    for (const key of fields) $(key).value = s.conditions?.[key] || "";
  }
  const conflict = s.canStart && o.recording ? "OBS で別の録画が進行中です。" : "";
  const problems = new Set([message, s.error, o.error, conflict].filter(Boolean));
  $("problem").textContent = [...problems].join("\n");
  $("problem").hidden = !problems.size;
  controls();
}

function offline() {
  current = null;
  controls();
  indicator("connection", "再接続中", "connection bad");
  indicator("state", "状態不明", "error");
  for (const key of ["unity", "obs", "record"]) indicator(key, "不明");
  $("problem").textContent = "PC と通信できません。再接続後に記録状態をご確認ください。";
  $("problem").hidden = false;
}

async function request(path, options) {
  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), 6000);
  try {
    const res = await fetch("/api/" + path, {...options, cache: "no-store", signal: controller.signal});
    return {ok: res.ok, data: await res.json()};
  } finally { clearTimeout(timeout); }
}

async function poll() {
  if (pending) return;
  clearTimeout(pollTimer);
  const version = ++generation;
  try {
    const {ok, data} = await request("status");
    if (!ok) throw new Error();
    if (version === generation) show(data);
  } catch {
    if (version === generation) offline();
  }
  if (version === generation) pollTimer = setTimeout(poll, current ? 1000 : 2500);
}

async function send(action) {
  if (pending || !current || $(action).disabled) return;
  pending = true;
  generation++;
  clearTimeout(pollTimer);
  controls();
  message = "";
  const conditions = Object.fromEntries(fields.map(k => [k, $(k).value.trim()]).filter(([,v]) => v));
  const body = action === "start" ? {memo: $("memo").value, conditions} : {experimentId: current.experimentId};
  try {
    const {ok, data} = await request("experiments/" + action, {
      method: "POST", headers: {"Content-Type": "application/json"}, body: JSON.stringify(body)
    });
    if (ok) show(data);
    else message = data.error;
  } catch {
    offline();
  } finally {
    pending = false;
    poll();
  }
}

$("start").onclick = () => send("start");
$("stop").onclick = () => send("stop");
document.addEventListener("visibilitychange", () => {
  if (!document.hidden) { current = null; controls(); poll(); }
});
poll();
