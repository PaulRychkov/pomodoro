export namespace activity {
	
	export class ActivityTotal {
	    activity: string;
	    kind: string;
	    category: string;
	    seconds: number;
	
	    static createFrom(source: any = {}) {
	        return new ActivityTotal(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.activity = source["activity"];
	        this.kind = source["kind"];
	        this.category = source["category"];
	        this.seconds = source["seconds"];
	    }
	}
	export class AgentStatus {
	    enabled: boolean;
	    model: string;
	    calls_today: number;
	    call_limit: number;
	    last_error: string;
	    paused_till?: string;
	
	    static createFrom(source: any = {}) {
	        return new AgentStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.model = source["model"];
	        this.calls_today = source["calls_today"];
	        this.call_limit = source["call_limit"];
	        this.last_error = source["last_error"];
	        this.paused_till = source["paused_till"];
	    }
	}
	export class AppTotal {
	    app: string;
	    kind: string;
	    seconds: number;
	
	    static createFrom(source: any = {}) {
	        return new AppTotal(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.app = source["app"];
	        this.kind = source["kind"];
	        this.seconds = source["seconds"];
	    }
	}
	export class InactiveInterval {
	    // Go type: time
	    from: any;
	    // Go type: time
	    to: any;
	    seconds: number;
	    activity: string;
	    app: string;
	    session_id?: number[];
	    paused_session: boolean;
	
	    static createFrom(source: any = {}) {
	        return new InactiveInterval(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = this.convertValues(source["from"], null);
	        this.to = this.convertValues(source["to"], null);
	        this.seconds = source["seconds"];
	        this.activity = source["activity"];
	        this.app = source["app"];
	        this.session_id = source["session_id"];
	        this.paused_session = source["paused_session"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class KindTotals {
	    useful_seconds: number;
	    remote_seconds: number;
	    rest_seconds: number;
	    inactive_screen_seconds: number;
	    unknown_seconds: number;
	
	    static createFrom(source: any = {}) {
	        return new KindTotals(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.useful_seconds = source["useful_seconds"];
	        this.remote_seconds = source["remote_seconds"];
	        this.rest_seconds = source["rest_seconds"];
	        this.inactive_screen_seconds = source["inactive_screen_seconds"];
	        this.unknown_seconds = source["unknown_seconds"];
	    }
	}
	export class TimelineEntry {
	    start: string;
	    end: string;
	    kind: string;
	    activity: string;
	    app: string;
	    title: string;
	    session_id: string;
	
	    static createFrom(source: any = {}) {
	        return new TimelineEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.start = source["start"];
	        this.end = source["end"];
	        this.kind = source["kind"];
	        this.activity = source["activity"];
	        this.app = source["app"];
	        this.title = source["title"];
	        this.session_id = source["session_id"];
	    }
	}
	export class Report {
	    date: string;
	    totals: KindTotals;
	    activities: ActivityTotal[];
	    apps: AppTotal[];
	    inactive_screen: InactiveInterval[];
	    pomodoros_paused_by_inactivity: number;
	    pomodoros_paused_by_rest: number;
	    segments: number;
	    timeline: TimelineEntry[];
	    browser: browserhistory.Report;
	
	    static createFrom(source: any = {}) {
	        return new Report(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.date = source["date"];
	        this.totals = this.convertValues(source["totals"], KindTotals);
	        this.activities = this.convertValues(source["activities"], ActivityTotal);
	        this.apps = this.convertValues(source["apps"], AppTotal);
	        this.inactive_screen = this.convertValues(source["inactive_screen"], InactiveInterval);
	        this.pomodoros_paused_by_inactivity = source["pomodoros_paused_by_inactivity"];
	        this.pomodoros_paused_by_rest = source["pomodoros_paused_by_rest"];
	        this.segments = source["segments"];
	        this.timeline = this.convertValues(source["timeline"], TimelineEntry);
	        this.browser = this.convertValues(source["browser"], browserhistory.Report);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SessionActivity {
	    session_id: number[];
	    useful_seconds: number;
	    activities: ActivityTotal[];
	
	    static createFrom(source: any = {}) {
	        return new SessionActivity(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.session_id = source["session_id"];
	        this.useful_seconds = source["useful_seconds"];
	        this.activities = this.convertValues(source["activities"], ActivityTotal);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Status {
	    tracking: boolean;
	    kind: string;
	    activity: string;
	    category: string;
	    app: string;
	    title: string;
	    summary: string;
	    detector: string;
	    // Go type: time
	    since?: any;
	    // Go type: time
	    rest_since?: any;
	    idle_seconds: number;
	    idle_limit_seconds: number;
	    agent: AgentStatus;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tracking = source["tracking"];
	        this.kind = source["kind"];
	        this.activity = source["activity"];
	        this.category = source["category"];
	        this.app = source["app"];
	        this.title = source["title"];
	        this.summary = source["summary"];
	        this.detector = source["detector"];
	        this.since = this.convertValues(source["since"], null);
	        this.rest_since = this.convertValues(source["rest_since"], null);
	        this.idle_seconds = source["idle_seconds"];
	        this.idle_limit_seconds = source["idle_limit_seconds"];
	        this.agent = this.convertValues(source["agent"], AgentStatus);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace browserhistory {
	
	export class DomainTotal {
	    domain: string;
	    visits: number;
	    seconds: number;
	
	    static createFrom(source: any = {}) {
	        return new DomainTotal(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.domain = source["domain"];
	        this.visits = source["visits"];
	        this.seconds = source["seconds"];
	    }
	}
	export class VisitEntry {
	    time: string;
	    url: string;
	    title: string;
	    domain: string;
	    origin: string;
	    origin_device: string;
	    duration_seconds: number;
	    browser: string;
	    device_id: string;
	
	    static createFrom(source: any = {}) {
	        return new VisitEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = source["time"];
	        this.url = source["url"];
	        this.title = source["title"];
	        this.domain = source["domain"];
	        this.origin = source["origin"];
	        this.origin_device = source["origin_device"];
	        this.duration_seconds = source["duration_seconds"];
	        this.browser = source["browser"];
	        this.device_id = source["device_id"];
	    }
	}
	export class YouTubeEntry {
	    time: string;
	    title: string;
	    url: string;
	    origin: string;
	    origin_device: string;
	
	    static createFrom(source: any = {}) {
	        return new YouTubeEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.time = source["time"];
	        this.title = source["title"];
	        this.url = source["url"];
	        this.origin = source["origin"];
	        this.origin_device = source["origin_device"];
	    }
	}
	export class Report {
	    visits: VisitEntry[];
	    youtube: YouTubeEntry[];
	    by_domain: DomainTotal[];
	
	    static createFrom(source: any = {}) {
	        return new Report(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.visits = this.convertValues(source["visits"], VisitEntry);
	        this.youtube = this.convertValues(source["youtube"], YouTubeEntry);
	        this.by_domain = this.convertValues(source["by_domain"], DomainTotal);
	    }

		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace engine {
	
	export class Binding {
	    label?: string;
	    task?: models.TaskRef;
	
	    static createFrom(source: any = {}) {
	        return new Binding(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.task = this.convertValues(source["task"], models.TaskRef);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class State {
	    phase: string;
	    next_phase: string;
	    paused: boolean;
	    session_id?: number[];
	    // Go type: time
	    started_at?: any;
	    // Go type: time
	    paused_at?: any;
	    paused_total_seconds: number;
	    planned_seconds: number;
	    remaining_seconds: number;
	    label?: string;
	    task?: models.TaskRef;
	    next_planned_seconds: number;
	    completed_today: number;
	    credit_today: number;
	    day_blocks: number[];
	    block_index: number;
	    pos_in_block: number;
	    block_size: number;
	    day_total: number;
	    day_complete: boolean;
	    sound_enabled: boolean;
	    settings_stamp: string;
	    resumes_focus: boolean;
	    awaits_return: boolean;
	
	    static createFrom(source: any = {}) {
	        return new State(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.phase = source["phase"];
	        this.next_phase = source["next_phase"];
	        this.paused = source["paused"];
	        this.session_id = source["session_id"];
	        this.started_at = this.convertValues(source["started_at"], null);
	        this.paused_at = this.convertValues(source["paused_at"], null);
	        this.paused_total_seconds = source["paused_total_seconds"];
	        this.planned_seconds = source["planned_seconds"];
	        this.remaining_seconds = source["remaining_seconds"];
	        this.label = source["label"];
	        this.task = this.convertValues(source["task"], models.TaskRef);
	        this.next_planned_seconds = source["next_planned_seconds"];
	        this.completed_today = source["completed_today"];
	        this.credit_today = source["credit_today"];
	        this.day_blocks = source["day_blocks"];
	        this.block_index = source["block_index"];
	        this.pos_in_block = source["pos_in_block"];
	        this.block_size = source["block_size"];
	        this.day_total = source["day_total"];
	        this.day_complete = source["day_complete"];
	        this.sound_enabled = source["sound_enabled"];
	        this.settings_stamp = source["settings_stamp"];
	        this.resumes_focus = source["resumes_focus"];
	        this.awaits_return = source["awaits_return"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace main {
	
	export class SlotPatch {
	    task?: models.TaskRef;
	    label?: string;
	    clear_binding: boolean;
	    focus_minutes?: number;
	    break_minutes?: number;
	
	    static createFrom(source: any = {}) {
	        return new SlotPatch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.task = this.convertValues(source["task"], models.TaskRef);
	        this.label = source["label"];
	        this.clear_binding = source["clear_binding"];
	        this.focus_minutes = source["focus_minutes"];
	        this.break_minutes = source["break_minutes"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace models {
	
	export class ActivityConfig {
	    track: boolean;
	    auto_focus: boolean;
	    auto_break: boolean;
	    browser_history: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ActivityConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.track = source["track"];
	        this.auto_focus = source["auto_focus"];
	        this.auto_break = source["auto_break"];
	        this.browser_history = source["browser_history"];
	    }
	}
	export class OverlayConfig {
	    size: number;
	    digits_size: number;
	    buttons_size: number;
	    circle_opacity: number;
	    digits_opacity: number;
	    buttons_opacity: number;
	    show_time: boolean;
	    pos_x?: number;
	    pos_y?: number;
	
	    static createFrom(source: any = {}) {
	        return new OverlayConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.size = source["size"];
	        this.digits_size = source["digits_size"];
	        this.buttons_size = source["buttons_size"];
	        this.circle_opacity = source["circle_opacity"];
	        this.digits_opacity = source["digits_opacity"];
	        this.buttons_opacity = source["buttons_opacity"];
	        this.show_time = source["show_time"];
	        this.pos_x = source["pos_x"];
	        this.pos_y = source["pos_y"];
	    }
	}
	export class PresetSlot {
	    focus_minutes: number;
	    break_minutes: number;
	
	    static createFrom(source: any = {}) {
	        return new PresetSlot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.focus_minutes = source["focus_minutes"];
	        this.break_minutes = source["break_minutes"];
	    }
	}
	export class Preset {
	    id: number[];
	    name: string;
	    slots: PresetSlot[];
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Preset(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.slots = this.convertValues(source["slots"], PresetSlot);
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class Session {
	    id: number[];
	    kind: string;
	    // Go type: time
	    started_at: any;
	    // Go type: time
	    ended_at?: any;
	    planned_duration_seconds: number;
	    outcome?: string;
	    // Go type: time
	    paused_at?: any;
	    paused_total_seconds: number;
	    label?: string;
	    task_source?: string;
	    task_external_id?: string;
	    task_title_snapshot?: string;
	    // Go type: time
	    relabeled_at?: any;
	    focus_seconds?: number;
	    credit_twelfths?: number;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Session(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.started_at = this.convertValues(source["started_at"], null);
	        this.ended_at = this.convertValues(source["ended_at"], null);
	        this.planned_duration_seconds = source["planned_duration_seconds"];
	        this.outcome = source["outcome"];
	        this.paused_at = this.convertValues(source["paused_at"], null);
	        this.paused_total_seconds = source["paused_total_seconds"];
	        this.label = source["label"];
	        this.task_source = source["task_source"];
	        this.task_external_id = source["task_external_id"];
	        this.task_title_snapshot = source["task_title_snapshot"];
	        this.relabeled_at = this.convertValues(source["relabeled_at"], null);
	        this.focus_seconds = source["focus_seconds"];
	        this.credit_twelfths = source["credit_twelfths"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Settings {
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
	    sound_file?: string;
	    overlay: OverlayConfig;
	    activity: ActivityConfig;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.focus_duration_seconds = source["focus_duration_seconds"];
	        this.short_break_seconds = source["short_break_seconds"];
	        this.long_break_seconds = source["long_break_seconds"];
	        this.day_blocks = source["day_blocks"];
	        this.day_start_minutes = source["day_start_minutes"];
	        this.day_end_minutes = source["day_end_minutes"];
	        this.window_share_percent = source["window_share_percent"];
	        this.auto_start_break = source["auto_start_break"];
	        this.auto_start_focus = source["auto_start_focus"];
	        this.sound_enabled = source["sound_enabled"];
	        this.sound_file = source["sound_file"];
	        this.overlay = this.convertValues(source["overlay"], OverlayConfig);
	        this.activity = this.convertValues(source["activity"], ActivityConfig);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TaskRef {
	    source: string;
	    external_id: string;
	    title_snapshot: string;
	
	    static createFrom(source: any = {}) {
	        return new TaskRef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.external_id = source["external_id"];
	        this.title_snapshot = source["title_snapshot"];
	    }
	}

}

export namespace plan {
	
	export class Advice {
	    idx: number;
	    title: string;
	    start_minutes?: number;
	    matches: boolean;
	    next: string;
	
	    static createFrom(source: any = {}) {
	        return new Advice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.idx = source["idx"];
	        this.title = source["title"];
	        this.start_minutes = source["start_minutes"];
	        this.matches = source["matches"];
	        this.next = source["next"];
	    }
	}
	export class PickerNode {
	    kind: string;
	    id: string;
	    name: string;
	    source: string;
	    bind_task_id: string;
	    today: boolean;
	    children: PickerNode[];
	
	    static createFrom(source: any = {}) {
	        return new PickerNode(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.id = source["id"];
	        this.name = source["name"];
	        this.source = source["source"];
	        this.bind_task_id = source["bind_task_id"];
	        this.today = source["today"];
	        this.children = this.convertValues(source["children"], PickerNode);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ScheduleEntry {
	    weekday: number;
	    preset_name: string;
	
	    static createFrom(source: any = {}) {
	        return new ScheduleEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.weekday = source["weekday"];
	        this.preset_name = source["preset_name"];
	    }
	}
	export class SlotView {
	    idx: number;
	    task?: models.TaskRef;
	    label?: string;
	    focus_minutes?: number;
	    break_minutes?: number;
	    start_minutes?: number;
	    end_minutes?: number;
	    period_start_minutes?: number;
	    period_end_minutes?: number;
	    window_id?: string;
	    window_title?: string;
	    pinned: boolean;
	    done: boolean;
	    overflow: boolean;
	    session_state: string;
	    elapsed_seconds?: number;
	    remaining_seconds?: number;
	
	    static createFrom(source: any = {}) {
	        return new SlotView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.idx = source["idx"];
	        this.task = this.convertValues(source["task"], models.TaskRef);
	        this.label = source["label"];
	        this.focus_minutes = source["focus_minutes"];
	        this.break_minutes = source["break_minutes"];
	        this.start_minutes = source["start_minutes"];
	        this.end_minutes = source["end_minutes"];
	        this.period_start_minutes = source["period_start_minutes"];
	        this.period_end_minutes = source["period_end_minutes"];
	        this.window_id = source["window_id"];
	        this.window_title = source["window_title"];
	        this.pinned = source["pinned"];
	        this.done = source["done"];
	        this.overflow = source["overflow"];
	        this.session_state = source["session_state"];
	        this.elapsed_seconds = source["elapsed_seconds"];
	        this.remaining_seconds = source["remaining_seconds"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace tasksclient {
	
	export class TaskOption {
	    source: string;
	    external_id: string;
	    title: string;
	    topic_path: string;
	
	    static createFrom(source: any = {}) {
	        return new TaskOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.external_id = source["external_id"];
	        this.title = source["title"];
	        this.topic_path = source["topic_path"];
	    }
	}

}

