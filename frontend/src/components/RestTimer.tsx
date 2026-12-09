import { useEffect, useState } from "react";

export function formatElapsed(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  if (h > 0) {
    return `${h}:${String(m).padStart(2, "0")}:${String(sec).padStart(2, "0")}`;
  }
  return `${m}:${String(sec).padStart(2, "0")}`;
}

export default function RestTimer({ since }: { since: string | null }) {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 500);
    return () => window.clearInterval(id);
  }, []);
  const start = since ? Date.parse(since) : NaN;
  const elapsed = Number.isNaN(start) ? 0 : (now - start) / 1000;
  return (
    <div data-testid="rest-timer" className="flex h-screen w-screen select-none items-center justify-center">
      <span
        data-testid="rest-digits"
        className="font-semibold tabular-nums"
        style={{
          fontSize: 18,
          color: "#B45309",
          textShadow: "0 0 6px rgba(255,255,255,0.95), 0 1px 2px rgba(255,255,255,0.95)",
        }}
        title="Сколько длится отдых: новости, игры, развлекательное видео"
      >
        {formatElapsed(elapsed)}
      </span>
    </div>
  );
}
