import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "../api";
import type { PickerNode, Phase, PlanSlot, SlotPatch } from "../types";

const REFETCH_MS = 60_000;

interface PlanInputs {
  version: number;
  completedToday: number;
  phase: Phase;
  paused: boolean;
}

export function usePlan({ version, completedToday, phase, paused }: PlanInputs) {
  const [plan, setPlan] = useState<PlanSlot[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [tree, setTree] = useState<PickerNode[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const readSeq = useRef(0);
  const writeEpoch = useRef(0);

  const applyList = useCallback((slots: PlanSlot[] | null) => {
    setPlan(slots ?? []);
    setLoaded(true);
  }, []);

  const applyWrite = useCallback(
    (slots: PlanSlot[] | null) => {
      writeEpoch.current++;
      applyList(slots);
    },
    [applyList],
  );

  const fetchPlan = useCallback(() => {
    const token = ++readSeq.current;
    const epoch = writeEpoch.current;
    api
      .getDayPlan()
      .then((slots) => {
        if (token !== readSeq.current || epoch !== writeEpoch.current) return;
        applyList(slots);
      })
      .catch(() => undefined);
  }, [applyList]);

  const loadTree = useCallback(() => api.getPickerTree().then(setTree).catch(() => undefined), []);

  useEffect(() => {
    void loadTree();
  }, [loadTree, version]);

  useEffect(() => {
    fetchPlan();
  }, [fetchPlan, version, completedToday, phase, paused]);

  useEffect(() => {
    const id = window.setInterval(fetchPlan, REFETCH_MS);
    return () => window.clearInterval(id);
  }, [fetchPlan]);

  const refresh = useCallback(() => {
    setBusy(true);
    Promise.all([api.refreshDayPlan(), loadTree()])
      .then(([slots]) => {
        applyWrite(slots);
        setError(null);
      })
      .catch(() => setError("Не удалось пересчитать план. Попробуй ещё раз."))
      .finally(() => setBusy(false));
  }, [applyWrite, loadTree]);

  const patchSlot = useCallback(
    (idx: number, patch: SlotPatch) => {
      setBusy(true);
      return api
        .setPlanSlot(idx, patch)
        .then((slots) => {
          applyWrite(slots);
          setError(null);
        })
        .catch(() => setError("Не удалось сохранить изменение плана. Попробуй ещё раз."))
        .finally(() => setBusy(false));
    },
    [applyWrite],
  );

  return { plan, loaded, tree, busy, error, dismissError: () => setError(null), refresh, patchSlot };
}

export type PlanModel = ReturnType<typeof usePlan>;
