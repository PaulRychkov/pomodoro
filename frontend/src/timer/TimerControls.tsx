import { Pause, Play, SkipForward, Square, CheckCheck, Coffee } from "lucide-react";
import { api } from "../api";
import { creditLabel } from "../credit";
import { useApp } from "../model/AppModel";
import Button from "../ui/Button";

export default function TimerControls() {
  const { state, timer, activeSlot, act } = useApp();
  const { active, isBreak, focusing, resumeParked, earnedNow } = timer;
  const startCurrent = () => (activeSlot ? api.startSlot(activeSlot.idx) : api.startFocus({ label: null, task: null }));

  if (!active) {
    return (
      <div className="flex w-full max-w-sm flex-col gap-2">
        <Button data-testid="btn-focus" variant="primary" size="large" icon={Play} wide onClick={() => act(startCurrent())}>
          {resumeParked ? "Продолжить" : "Фокус"}
        </Button>
        <div className="flex gap-2">
          <Button data-testid="btn-break" variant="tonal" icon={Coffee} className="flex-1" onClick={() => act(api.startBreak())}>
            Перерыв
          </Button>
        </div>
      </div>
    );
  }

  return (
    <div className="flex w-full max-w-sm flex-col gap-2">
      <Button
        data-testid="btn-pause"
        data-paused={state.paused}
        variant="primary"
        size="large"
        icon={state.paused ? Play : Pause}
        wide
        onClick={() => act(state.paused ? api.resume() : api.pause())}
      >
        {state.paused ? "Продолжить" : "Пауза"}
      </Button>
      <div className="flex gap-2">
        {isBreak && (
          <Button
            data-testid="btn-skip-break"
            variant="tonal"
            icon={SkipForward}
            className="flex-1"
            title={state.resumes_focus ? "Закончить перерыв и продолжить прерванный помидор" : "Отменить перерыв и сразу начать помидор той же темы"}
            onClick={() => act(api.skipBreak())}
          >
            {state.resumes_focus ? "К помидору" : "Новый помидор"}
          </Button>
        )}
        {focusing && (
          <Button
            data-testid="btn-complete"
            variant="tonal"
            icon={CheckCheck}
            className="flex-1"
            title="Закончить помидор сейчас: засчитается доля по фактическому фокусу"
            onClick={() => act(api.stop("completed"))}
          >
            Завершить
          </Button>
        )}
        <Button
          data-testid="btn-stop"
          variant="danger"
          icon={Square}
          className="flex-1"
          title={focusing ? "Бросить помидор без зачёта" : "Закончить перерыв"}
          onClick={() => act(api.stop(""))}
        >
          Стоп
        </Button>
      </div>
      {focusing && !state.paused && (
        <p data-testid="credit-hint" data-twelfths={earnedNow} className="text-center text-sub text-muted">
          Завершить сейчас — засчитается {creditLabel(earnedNow)}
          {earnedNow === 0 ? " (помидор не засчитается)" : " помидора"}
        </p>
      )}
    </div>
  );
}
