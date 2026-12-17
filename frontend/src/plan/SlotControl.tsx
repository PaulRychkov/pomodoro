import { Check, Pause, Play } from "lucide-react";
import { api } from "../api";
import { useApp } from "../model/AppModel";
import { controlTitle, type SlotView } from "./slotView";

export default function SlotControl({ view }: { view: SlotView }) {
  const { state, act, plan } = useApp();
  const { slot, here, running } = view;
  if (slot.done) {
    return (
      <span className="flex h-12 w-12 shrink-0 items-center justify-center text-muted" aria-hidden>
        <Check size={18} />
      </span>
    );
  }
  const title = controlTitle(view, state.phase);
  const action = running ? "pause" : here ? "resume" : "start";
  return (
    <button
      type="button"
      data-testid="slot-control"
      data-action={action}
      title={title}
      aria-label={title}
      disabled={plan.busy}
      onClick={() => act(running ? api.pause() : here ? api.resume() : api.startSlot(slot.idx))}
      className="focus-ring group/control flex h-12 w-12 shrink-0 items-center justify-center disabled:opacity-40"
    >
      <span
        className={`flex h-8 w-8 items-center justify-center rounded-full ${
          here ? "bg-accent text-white" : "border border-mist bg-surface text-accent group-hover/control:bg-pressed"
        }`}
      >
        {running ? <Pause size={16} aria-hidden /> : <Play size={16} aria-hidden />}
      </span>
    </button>
  );
}
