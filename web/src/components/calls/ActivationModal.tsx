import { useEffect, useRef, useState } from "react";
import { api, apiMessage } from "../../api";
import { Button, Modal } from "../ui";
import { useI18n } from "../../lib/i18n";

interface ActivationCall { id: string; number?: string; direction?: string; state: string; sipCode?: number; reason?: string; endedAt?: string; uriScheme?: string }
interface Reader { id: string; label: string }

export function ActivationModal({ devices, onClose }: { devices: Reader[]; onClose: () => void }) {
  const { t } = useI18n();
  const [device, setDevice] = useState(devices[0]?.id ?? "");
  const [uriScheme, setUriScheme] = useState("tel-context");
  const [call, setCall] = useState<ActivationCall | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [listening, setListening] = useState(false);
  const socket = useRef<WebSocket | null>(null);
  const audio = useRef<AudioContext | null>(null);
  const nextAudioTime = useRef(0);
  const active = !!call && !call.endedAt && call.state !== "ended" && call.state !== "failed";
  const path = `/devices/${encodeURIComponent(device)}/calls`;

  useEffect(() => {
    if (!device) return;
    const controller = new AbortController();
    api<{ calls: ActivationCall[] }>(path, { signal: controller.signal }).then((result) => {
      if (controller.signal.aborted) return;
      const current = result.calls.find((item) => item.number === "200" && item.direction === "outgoing" && !item.endedAt && item.state !== "ended" && item.state !== "failed");
      if (current) setCall(current);
    }).catch(() => { /* Dial reports readiness and carrier errors on explicit user action. */ });
    return () => controller.abort();
  }, [device, path]);

  function stopAudio() {
    socket.current?.close(); socket.current = null;
    void audio.current?.close(); audio.current = null;
    setListening(false);
  }
  useEffect(() => () => { socket.current?.close(); void audio.current?.close(); }, []);
  useEffect(() => {
    if (!active || !call) return;
    const controller = new AbortController();
    const poll = async () => {
      try {
        const result = await api<{ calls: ActivationCall[] }>(path, { signal: controller.signal });
        const current = result.calls.find((item) => item.id === call.id);
        if (!controller.signal.aborted && current) setCall(current);
      } catch (err) { if (!controller.signal.aborted) setError(apiMessage(err)); }
    };
    const timer = window.setInterval(() => void poll(), 1500);
    return () => { controller.abort(); window.clearInterval(timer); };
  }, [active, call?.id, path]);
  useEffect(() => { if (!active) stopAudio(); }, [active]);

  async function dial() {
    setBusy(true); setError(""); stopAudio();
    try { const result = await api<{ call: ActivationCall }>(`${path}/dial`, { method: "POST", body: { number: "200", uriScheme } }); setCall({ ...result.call, uriScheme }); }
    catch (err) { setError(apiMessage(err)); }
    finally { setBusy(false); }
  }
  async function action(kind: "hangup" | "dtmf", digit?: string) {
    if (!call) return;
    setBusy(true); setError("");
    try {
      await api(`${path}/${kind}`, { method: "POST", body: { callId: call.id, ...(digit ? { digit } : {}) } });
      if (kind === "hangup") { stopAudio(); setCall({ ...call, state: "ended", endedAt: new Date().toISOString() }); }
    } catch (err) { setError(apiMessage(err)); }
    finally { setBusy(false); }
  }
  async function listen() {
    setError("");
    try {
      const context = new AudioContext(); audio.current = context; await context.resume();
      nextAudioTime.current = 0;
      const url = new URL(`/api${path}/media`, window.location.href);
      url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
      url.searchParams.set("call_id", call!.id);
      const ws = new WebSocket(url); ws.binaryType = "arraybuffer"; socket.current = ws;
      ws.onopen = () => setListening(true);
      ws.onerror = () => { setError(t("通话音频连接失败")); stopAudio(); };
      ws.onclose = () => { if (socket.current === ws) stopAudio(); };
      ws.onmessage = (event: MessageEvent<ArrayBuffer>) => {
        const samples = new DataView(event.data);
        const count = Math.floor(samples.byteLength / 2);
        if (!count) return;
        const buffer = context.createBuffer(1, count, 8000);
        const data = buffer.getChannelData(0);
        for (let index = 0; index < count; index++) data[index] = samples.getInt16(index * 2, true) / 32768;
        const source = context.createBufferSource(); source.buffer = buffer; source.connect(context.destination);
        const start = Math.max(context.currentTime + 0.03, nextAudioTime.current);
        source.start(start); nextAudioTime.current = start + buffer.duration;
      };
    } catch (err) { stopAudio(); setError(apiMessage(err)); }
  }

  return <Modal open title={t("2degrees 激活")} onClose={onClose}>
    <div className="space-y-4">
      <p className="text-sm text-gray-600 dark:text-gray-300">{t("选择已注册 IMS 的 2degrees 读卡器，手动拨打 200。听到语音提示后可按键。请在运营商后台检查 Active 状态。")}</p>
      <label className="block text-sm">{t("设备")}
        <select className="mt-2 block w-full rounded border bg-transparent p-2" value={device} disabled={active || busy} onChange={(event) => { setDevice(event.target.value); setCall(null); }}>
          {devices.map((item) => <option key={item.id} value={item.id}>{item.label}</option>)}
        </select>
      </label>
      <label className="block text-sm">{t("拨号地址格式")}
        <select className="mt-2 block w-full rounded border bg-transparent p-2" value={uriScheme} disabled={active || busy} onChange={(event) => setUriScheme(event.target.value)}>
          <option value="tel-context">{t("TEL 格式（当前）")}</option>
          <option value="sip-user-phone">{t("SIP 格式（备用）")}</option>
        </select>
      </label>
      <div className="flex flex-wrap gap-2">
        <Button disabled={!device || active || busy} onClick={() => void dial()}>{t("拨打 200")}</Button>
        <Button disabled={!active || busy} onClick={() => void action("hangup")}>{t("挂断")}</Button>
        <Button disabled={!call || !["active", "early_media"].includes(call.state) || busy} onClick={() => listening ? stopAudio() : void listen()}>{listening ? t("停止收听") : t("收听语音")}</Button>
      </div>
      {call && <p className="break-all text-sm" role="status">{call.state}{call.uriScheme ? ` · ${call.uriScheme}` : ""}{call.sipCode ? ` · SIP ${call.sipCode}` : ""}{call.reason ? ` · ${call.reason}` : ""}</p>}
      <div className="grid grid-cols-3 gap-2">{"123456789*0#".split("").map((digit) => <Button key={digit} disabled={call?.state !== "active" || busy} onClick={() => void action("dtmf", digit)}>{digit}</Button>)}</div>
      {error && <p role="alert" className="text-sm text-red-600">{error}</p>}
      <p className="text-xs text-gray-500">{t("关闭窗口不会挂断通话；通话最长保留 5 分钟。激活结果以运营商后台为准。")}</p>
    </div>
  </Modal>;
}
