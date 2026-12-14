export type Phase = "idle" | "focus" | "short_break" | "long_break";

export interface TaskRef {
  source: string;
  external_id: string;
  title_snapshot: string;
}

export interface Binding {
  label: string | null;
  task: TaskRef | null;
}

export interface State {
  phase: Phase;
  next_phase: Phase;
  paused: boolean;
  session_id: string | null;
  started_at: string | null;
  paused_at: string | null;
  paused_total_seconds: number;
  planned_seconds: number;
  next_planned_seconds: number;
  remaining_seconds: number;
  label: string | null;
  task: TaskRef | null;
  completed_today: number;
  credit_today: number;
  day_blocks: number[];
  block_index: number;
  pos_in_block: number;
  block_size: number;
  day_total: number;
  day_complete: boolean;
  sound_enabled: boolean;
  elsewhere?: { device: string; kind: string; label: string | null; task: TaskRef | null; remaining_seconds: number; planned_seconds: number };
  settings_stamp: string;
  resumes_focus?: boolean;
  awaits_return?: boolean;
}

export interface StatePush {
  state: State;
  reason: string;
}

export interface OverlayConfig {
  size: number;
  digits_size: number;
  buttons_size: number;
  circle_opacity: number;
  digits_opacity: number;
  buttons_opacity: number;
  show_time: boolean;
  pos_x?: number | null;
  pos_y?: number | null;
}

export interface Settings {
  focus_duration_seconds: number;
  short_break_seconds: number;
  long_break_seconds: number;
  day_blocks: number[];
  day_start_minutes: number;
  day_end_minutes: number;
  window_share_percent: number;
  auto_start_break: boolean;
  auto_start_focus: boolean;
  sound_enabled: boolean;
  sound_file: string | null;
  overlay: OverlayConfig;
  activity?: ActivityConfig;
}

export interface ActivityConfig {
  track: boolean;
  auto_focus: boolean;
  auto_break: boolean;
  browser_history?: boolean;
  plaque?: boolean;
}

export interface SyncStatus {
  url: string;
  last_ok: string;
  last_error: string;
}

export type ActivityKind = "useful" | "unplanned" | "rest" | "idle" | "remote" | "unknown";

export interface AgentStatus {
  enabled: boolean;
  model: string;
  calls_today: number;
  call_limit: number;
  last_error: string;
  paused_till?: string;
}

export interface ActivityStatus {
  tracking: boolean;
  kind: ActivityKind | "";
  activity: string;
  category: string;
  app: string;
  title: string;
  summary: string;
  topic?: string;
  detail?: string;
  call?: string;
  detector: string;
  since: string | null;
  rest_since: string | null;
  idle_seconds: number;
  idle_limit_seconds: number;
  agent: AgentStatus;
}

export interface ActivityTotal {
  activity: string;
  kind: ActivityKind;
  category: string;
  seconds: number;
}

export interface SessionActivity {
  session_id: string;
  useful_seconds: number;
  activities: ActivityTotal[];
}

export interface PlanAdvice {
  idx: number;
  title: string;
  start_minutes: number | null;
  matches: boolean;
  next: string;
}

export interface InactiveInterval {
  from: string;
  to: string;
  seconds: number;
  activity: string;
  app: string;
  session_id?: string;
  paused_session: boolean;
}

export interface ActivityReport {
  date: string;
  totals: {
    useful_seconds: number;
    unplanned_seconds?: number;
    remote_seconds: number;
    rest_seconds: number;
    inactive_screen_seconds: number;
    unknown_seconds: number;
  };
  activities: ActivityTotal[];
  topics?: { topic: string; kind: ActivityKind; category: string; seconds: number }[];
  apps: { app: string; kind: ActivityKind; seconds: number }[];
  inactive_screen: InactiveInterval[];
  pomodoros_paused_by_inactivity: number;
  pomodoros_paused_by_rest: number;
  segments: number;
  timeline?: TimelineEntry[];
  browser?: BrowserReport;
}

export interface TimelineEntry {
  start: string;
  end: string;
  kind: "useful" | "unplanned" | "remote" | "rest" | "inactive_screen" | "unknown";
  category?: string;
  activity: string;
  topics?: string[];
  details?: string[];
  app: string;
  title: string;
  session_id: string;
}

export interface BrowserVisit {
  time: string;
  url: string;
  title: string;
  domain: string;
  origin: "local" | "synced";
  origin_device: string;
  duration_seconds: number;
  browser: string;
  device_id: string;
}

export interface YouTubeView {
  time: string;
  title: string;
  url: string;
  origin: "local" | "synced";
  origin_device: string;
}

export interface BrowserReport {
  visits: BrowserVisit[];
  youtube: YouTubeView[];
  by_domain: { domain: string; visits: number; seconds: number }[];
}

export interface Session {
  id: string;
  kind: "focus" | "break";
  started_at: string;
  ended_at: string | null;
  planned_duration_seconds: number;
  outcome: "completed" | "abandoned" | "interrupted" | null;
  paused_at: string | null;
  paused_total_seconds: number;
  label: string | null;
  task_source: string | null;
  task_external_id: string | null;
  task_title_snapshot: string | null;
  relabeled_at: string | null;
  focus_seconds: number | null;
  credit_twelfths: number | null;
  created_at: string;
}

export interface TaskOption {
  source: string;
  external_id: string;
  title: string;
  topic_path: string;
}

export interface PickerNode {
  kind: "topic" | "task";
  id: string;
  name: string;
  source: string;
  bind_task_id: string;
  today: boolean;
  children: PickerNode[] | null;
}

export interface PlanSlot {
  idx: number;
  task: TaskRef | null;
  label: string | null;
  focus_minutes: number | null;
  start_minutes: number | null;
  end_minutes: number | null;
  break_minutes: number | null;
  period_start_minutes: number | null;
  period_end_minutes: number | null;
  window_id: string | null;
  window_title: string | null;
  pinned: boolean;
  done: boolean;
  overflow: boolean;
  session_state: "" | "running" | "paused" | "done" | "stopped";
  elapsed_seconds: number | null;
  remaining_seconds: number | null;
}

export interface SlotPatch {
  task?: TaskRef | null;
  label?: string | null;
  clear_binding?: boolean;
  focus_minutes?: number | null;
  break_minutes?: number | null;
}

export interface PresetSlot {
  focus_minutes: number;
  break_minutes: number;
}

export interface Preset {
  id: string;
  name: string;
  slots: PresetSlot[];
}

export interface ScheduleEntry {
  weekday: number;
  preset_name: string;
}
