import { Pause, Play, SkipForward, Square, CheckCheck, Coffee, X } from "lucide-react";
import { api } from "../api";
import { creditPhrase } from "../credit";
import { useApp } from "../model/AppModel";
import Button from "../ui/Button";

export default function TimerControls() {
  const { state, timer, activeSlot, act } = useApp();
  const { active, isBreak, focusing, resumeParked, earnedNow } = timer;
  const startCurrent = () => (activeSlot ? api.startSlot(activeSlot.idx) : api.startFocus({ label: null, task: null }));

  if (!active) {
    const breakFirst = state.next_phase !== "focus";
    const focusButton = (
      <Button
        data-testid="btn-focus"
        variant={breakFirst ? "tonal" : "primary"}
        size={breakFirst ? "regular" : "large"}
        icon={Play}
        wide
        onClick={() => act(startCurrent())}
      >
        {resumeParked ? "Продолжить" : "Фокус"}
      </Button>
    );
    const breakButton = (
      <Button
        data-testid="btn-break"
        variant={breakFirst ? "primary" : "tonal"}
        size={breakFirst ? "large" : "regular"}
        icon={Coffee}
        wide
        onClick={() => act(api.startBreak())}
      >
        Перерыв
      </Button>
    );
    return (
      <div className="timer-controls flex w-full max-w-sm flex-col gap-2">
        {breakFirst ? breakButton : focusButton}
        {breakFirst ? focusButton : breakButton}
      </div>
    );
  }

  return (
    <div className="timer-controls flex w-full max-w-sm flex-col gap-2">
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
      <div className="grid grid-cols-[minmax(0,3fr)_minmax(0,2fr)] gap-2">
        {isBreak && (
          <Button
            data-testid="btn-skip-break"
            variant="tonal"
            icon={SkipForward}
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
            title="Закончить помидор сейчас: засчитается доля по фактическому фокусу"
            onClick={() => act(api.stop("completed"))}
          >
            Завершить
          </Button>
        )}
        <Button
          data-testid="btn-stop"
          variant={focusing ? "drop" : "danger"}
          icon={focusing ? X : Square}
          title={focusing ? "Бросить помидор без зачёта" : "Закончить перерыв"}
          onClick={() => act(api.stop(""))}
        >
          {focusing ? "Бросить" : "Стоп"}
        </Button>
      </div>
      {focusing && !state.paused && (
        <p data-testid="credit-hint" data-twelfths={earnedNow} className="text-center text-sub text-muted wide:text-cap">
          Если завершить сейчас, {creditPhrase(earnedNow)}
        </p>
      )}
    </div>
  );
}
