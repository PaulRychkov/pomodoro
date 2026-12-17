import { useCallback, useEffect, useState } from "react";
import { api } from "../api";
import type { Binding, Session } from "../types";

export function useSessions(version: number) {
  const [sessions, setSessions] = useState<Session[]>([]);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(() => {
    api
      .listTodaySessions()
      .then((list) => setSessions((list ?? []).filter((s) => s.kind === "focus" && s.ended_at)))
      .catch(() => setError("Не удалось загрузить помидоры. Попробуй обновить позже."));
  }, []);

  useEffect(load, [load, version]);

  const relabel = useCallback(
    (id: string, binding: Binding) =>
      api
        .relabel(id, binding)
        .then(() => {
          setError(null);
          load();
          return true;
        })
        .catch(() => {
          setError("Не удалось сохранить привязку. Попробуй ещё раз.");
          return false;
        }),
    [load],
  );

  return { sessions, error, relabel };
}
