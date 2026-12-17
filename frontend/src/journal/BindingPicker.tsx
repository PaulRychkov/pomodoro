import { useEffect, useState } from "react";
import { api } from "../api";
import type { Binding, TaskOption } from "../types";
import Button from "../ui/Button";
import { TextInput } from "../ui/Fields";
import Segmented from "../ui/Segmented";

const SEARCH_DELAY_MS = 300;

type Mode = "label" | "task";

function TaskSearch({ onChange }: { onChange: (b: Binding) => void }) {
  const [query, setQuery] = useState("");
  const [options, setOptions] = useState<TaskOption[]>([]);
  const [searchError, setSearchError] = useState<string | null>(null);
  const [searching, setSearching] = useState(false);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setSearching(true);
      api
        .searchTasks(query)
        .then((found) => {
          setOptions(found ?? []);
          setSearchError(null);
        })
        .catch(() => {
          setOptions([]);
          setSearchError("Источник задач недоступен. Проверь связь и попробуй ещё раз.");
        })
        .finally(() => setSearching(false));
    }, SEARCH_DELAY_MS);
    return () => window.clearTimeout(timer);
  }, [query]);

  return (
    <div className="space-y-2">
      <TextInput data-testid="binding-search" aria-label="Поиск задачи" placeholder="Поиск задачи" value={query} onChange={(e) => setQuery(e.target.value)} />
      {searchError ? (
        <p data-testid="binding-search-error" className="text-sub">
          {searchError}
        </p>
      ) : searching ? (
        <p className="text-sub text-muted">Ищу…</p>
      ) : (
        <ul className="max-h-60 overflow-y-auto">
          {options.map((o) => (
            <li key={o.source + o.external_id}>
              <button
                type="button"
                data-testid="binding-option"
                data-id={o.external_id}
                className="focus-ring press min-h-12 w-full rounded-ctl px-3 text-left text-body wide:min-h-9 wide:text-sub"
                onClick={() => onChange({ label: null, task: { source: o.source, external_id: o.external_id, title_snapshot: o.title } })}
              >
                {o.title}
              </button>
            </li>
          ))}
          {options.length === 0 && (
            <li data-testid="binding-empty" className="px-3 py-3 text-sub text-muted">
              Ничего не найдено
            </li>
          )}
        </ul>
      )}
    </div>
  );
}

function LabelEntry({ onChange }: { onChange: (b: Binding) => void }) {
  const [text, setText] = useState("");
  const submit = () => {
    const label = text.trim();
    if (label) onChange({ label, task: null });
  };
  return (
    <div className="flex items-center gap-2">
      <TextInput
        data-testid="binding-label-input"
        aria-label="Метка"
        placeholder="Чем занимался?"
        value={text}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") submit();
        }}
      />
      <Button data-testid="binding-label-save" variant="tonal" disabled={!text.trim()} onClick={submit}>
        Сохранить
      </Button>
    </div>
  );
}

export default function BindingPicker({ onChange }: { onChange: (b: Binding) => void }) {
  const [mode, setMode] = useState<Mode>("label");
  return (
    <div data-testid="binding-picker" className="space-y-3">
      <Segmented
        label="Привязка"
        value={mode}
        options={[
          { value: "label", title: "Метка", testId: "binding-mode-label" },
          { value: "task", title: "Задача", testId: "binding-mode-task" },
        ]}
        onChange={setMode}
      />
      {mode === "label" ? <LabelEntry onChange={onChange} /> : <TaskSearch onChange={onChange} />}
    </div>
  );
}
