import { useState } from "react";
import { countOf, humanMinutes } from "../format";
import { formatCreditSum } from "../credit";
import { useApp } from "../model/AppModel";
import { useSessions } from "../model/useSessions";
import type { Binding } from "../types";
import { RowList } from "../ui/Row";
import SessionRow from "./SessionRow";
import { creditOf, focusSeconds } from "./sessionFacts";

export default function SessionList() {
  const { sessionsVersion } = useApp();
  const { sessions, running, error, relabel } = useSessions(sessionsVersion);
  const [editing, setEditing] = useState<string | null>(null);

  const save = (id: string, binding: Binding) => {
    void relabel(id, binding).then((saved) => {
      if (saved) setEditing(null);
    });
  };

  const focusTotal = sessions.reduce((sum, s) => sum + focusSeconds(s), 0);
  const creditTotal = sessions.reduce((sum, s) => sum + creditOf(s), 0) / 12;

  return (
    <div data-testid="sessions-today" className="pb-6">
      {error && (
        <p data-testid="sessions-error" role="alert" className="px-5 pb-2 text-sub wide:px-7">
          {error}
        </p>
      )}
      {sessions.length === 0 ? (
        <div data-testid="sessions-empty" className="px-6 py-12 text-center">
          <p className="text-body font-semibold">{running ? "Первый помидор ещё идёт" : "Пока пусто"}</p>
          <p className="pt-1 text-sub text-muted">
            {running ? "Он появится здесь, когда закончится." : "Запусти первый помидор — он появится здесь."}
          </p>
        </div>
      ) : (
        <>
          <p data-testid="sessions-summary" className="px-5 pb-2 pt-3 text-sub text-soft wide:px-7">
            {countOf(sessions.length, "помидор", "помидора", "помидоров")} · фокус {humanMinutes(focusTotal)} · засчитано {formatCreditSum(creditTotal)}
          </p>
          <RowList>
            {sessions.map((s) => (
              <SessionRow
                key={s.id}
                session={s}
                editing={editing === s.id}
                onToggle={() => setEditing(editing === s.id ? null : s.id)}
                onSave={(binding) => save(s.id, binding)}
              />
            ))}
          </RowList>
        </>
      )}
    </div>
  );
}
