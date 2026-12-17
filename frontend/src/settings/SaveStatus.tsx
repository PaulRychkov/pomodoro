import { Check, TriangleAlert } from "lucide-react";
import type { SaveState } from "../settingsForm";

const WORDS = { idle: "Изменения применяются сразу", saving: "Сохраняю…", saved: "Сохранено" };

export default function SaveStatus({ save }: { save: SaveState }) {
  if (save.kind === "failed") {
    return (
      <p data-testid="settings-error" role="alert" title={save.error} className="flex items-start gap-2 text-sub text-ink">
        <TriangleAlert size={18} aria-hidden className="mt-0.5 shrink-0 text-danger" />
        <span className="min-w-0 break-words">Не сохранилось: {save.error}</span>
      </p>
    );
  }
  return (
    <p data-testid="settings-status" data-state={save.kind} className="flex items-center gap-2 text-sub text-muted">
      {save.kind === "saved" && <Check size={18} aria-hidden className="shrink-0 text-success" />}
      {WORDS[save.kind]}
    </p>
  );
}
