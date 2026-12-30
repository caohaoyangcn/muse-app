export namespace api {
	
	export class HighlightItem {
	    highlight: video.Highlight;
	    video: video.Video;
	
	    static createFrom(source: any = {}) {
	        return new HighlightItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.highlight = this.convertValues(source["highlight"], video.Highlight);
	        this.video = this.convertValues(source["video"], video.Video);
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
	export class Library {
	
	
	    static createFrom(source: any = {}) {
	        return new Library(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	
	    }
	}
	export class SimilarVideo {
	    video: video.Video;
	    score: number;
	    reasons: string[];
	
	    static createFrom(source: any = {}) {
	        return new SimilarVideo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.video = this.convertValues(source["video"], video.Video);
	        this.score = source["score"];
	        this.reasons = source["reasons"];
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
	export class SubtitlePipelineState {
	    paused: boolean;
	    queued: number;
	    running: number;
	    pausedTasks: number;
	    ready: number;
	    partial: number;
	    failed: number;
	    currentVideoId?: number;
	    currentName?: string;
	    currentStep?: string;
	    currentProgress?: number;
	
	    static createFrom(source: any = {}) {
	        return new SubtitlePipelineState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.paused = source["paused"];
	        this.queued = source["queued"];
	        this.running = source["running"];
	        this.pausedTasks = source["pausedTasks"];
	        this.ready = source["ready"];
	        this.partial = source["partial"];
	        this.failed = source["failed"];
	        this.currentVideoId = source["currentVideoId"];
	        this.currentName = source["currentName"];
	        this.currentStep = source["currentStep"];
	        this.currentProgress = source["currentProgress"];
	    }
	}
	export class SubtitleSetupState {
	    config: subtitle.Config;
	    resolvedModelDir: string;
	    models: subtitle.ModelStatus[];
	    environment: subtitle.EnvironmentStatus;
	    modelReady: boolean;
	    modelProblem?: string;
	    ready: boolean;
	    backfillPending: number;
	    backfillReady: boolean;
	    backfillProblem?: string;
	
	    static createFrom(source: any = {}) {
	        return new SubtitleSetupState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.config = this.convertValues(source["config"], subtitle.Config);
	        this.resolvedModelDir = source["resolvedModelDir"];
	        this.models = this.convertValues(source["models"], subtitle.ModelStatus);
	        this.environment = this.convertValues(source["environment"], subtitle.EnvironmentStatus);
	        this.modelReady = source["modelReady"];
	        this.modelProblem = source["modelProblem"];
	        this.ready = source["ready"];
	        this.backfillPending = source["backfillPending"];
	        this.backfillReady = source["backfillReady"];
	        this.backfillProblem = source["backfillProblem"];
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
	export class TaskCenterDetail {
	    task: tasks.Task;
	    video?: video.Video;
	    attempts: tasks.Attempt[];
	    workItems: tasks.WorkItem[];
	
	    static createFrom(source: any = {}) {
	        return new TaskCenterDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.task = this.convertValues(source["task"], tasks.Task);
	        this.video = this.convertValues(source["video"], video.Video);
	        this.attempts = this.convertValues(source["attempts"], tasks.Attempt);
	        this.workItems = this.convertValues(source["workItems"], tasks.WorkItem);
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
	export class TaskCenterFacets {
	    types: Record<string, number>;
	    states: Record<string, number>;
	    outcomes: Record<string, number>;
	    triggers: Record<string, number>;
	    statuses: Record<string, number>;
	    retryable: number;
	
	    static createFrom(source: any = {}) {
	        return new TaskCenterFacets(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.types = source["types"];
	        this.states = source["states"];
	        this.outcomes = source["outcomes"];
	        this.triggers = source["triggers"];
	        this.statuses = source["statuses"];
	        this.retryable = source["retryable"];
	    }
	}
	export class TaskCenterItem {
	    task: tasks.Task;
	    video?: video.Video;
	
	    static createFrom(source: any = {}) {
	        return new TaskCenterItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.task = this.convertValues(source["task"], tasks.Task);
	        this.video = this.convertValues(source["video"], video.Video);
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
	export class TaskCenterPage {
	    items: TaskCenterItem[];
	    total: number;
	    facets: TaskCenterFacets;
	
	    static createFrom(source: any = {}) {
	        return new TaskCenterPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], TaskCenterItem);
	        this.total = source["total"];
	        this.facets = this.convertValues(source["facets"], TaskCenterFacets);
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
	export class TrashSnapshot {
	    videos: video.Video[];
	    retentionDays: number;
	
	    static createFrom(source: any = {}) {
	        return new TrashSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.videos = this.convertValues(source["videos"], video.Video);
	        this.retentionDays = source["retentionDays"];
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
	export class VideoSubtitleState {
	    record?: subtitle.Record;
	    task?: tasks.Task;
	    pipelinePaused: boolean;
	
	    static createFrom(source: any = {}) {
	        return new VideoSubtitleState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.record = this.convertValues(source["record"], subtitle.Record);
	        this.task = this.convertValues(source["task"], tasks.Task);
	        this.pipelinePaused = source["pipelinePaused"];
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

export namespace backup {
	
	export class ActiveTask {
	    taskId: number;
	    state: string;
	    percent: number;
	    done: number;
	    total: number;
	    unit: string;
	    step: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new ActiveTask(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.taskId = source["taskId"];
	        this.state = source["state"];
	        this.percent = source["percent"];
	        this.done = source["done"];
	        this.total = source["total"];
	        this.unit = source["unit"];
	        this.step = source["step"];
	        this.message = source["message"];
	    }
	}
	export class ResticInfo {
	    available: boolean;
	    version: string;
	    path: string;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new ResticInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.version = source["version"];
	        this.path = source["path"];
	        this.error = source["error"];
	    }
	}
	export class RestoreRequest {
	    mode: string;
	    destination: string;
	    pauseSubtitles: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RestoreRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mode = source["mode"];
	        this.destination = source["destination"];
	        this.pauseSubtitles = source["pauseSubtitles"];
	    }
	}
	export class RestoreState {
	    running: boolean;
	    snapshotId: string;
	    phase: string;
	    percent: number;
	    filesDone: number;
	    filesTotal: number;
	    bytesDone: number;
	    bytesTotal: number;
	    error: string;
	    mode: string;
	    resultDir: string;
	    restartRequired: boolean;
	    ready: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RestoreState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.running = source["running"];
	        this.snapshotId = source["snapshotId"];
	        this.phase = source["phase"];
	        this.percent = source["percent"];
	        this.filesDone = source["filesDone"];
	        this.filesTotal = source["filesTotal"];
	        this.bytesDone = source["bytesDone"];
	        this.bytesTotal = source["bytesTotal"];
	        this.error = source["error"];
	        this.mode = source["mode"];
	        this.resultDir = source["resultDir"];
	        this.restartRequired = source["restartRequired"];
	        this.ready = source["ready"];
	    }
	}
	export class Run {
	    id: number;
	    snapshotId: string;
	    trigger: string;
	    status: string;
	    startedAt: number;
	    finishedAt: number;
	    addedBytes: number;
	    fileCount: number;
	    errorCode: string;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new Run(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.snapshotId = source["snapshotId"];
	        this.trigger = source["trigger"];
	        this.status = source["status"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	        this.addedBytes = source["addedBytes"];
	        this.fileCount = source["fileCount"];
	        this.errorCode = source["errorCode"];
	        this.error = source["error"];
	    }
	}
	export class ScopeCategory {
	    key: string;
	    count: number;
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new ScopeCategory(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.count = source["count"];
	        this.bytes = source["bytes"];
	    }
	}
	export class Snapshot {
	    id: string;
	    shortId: string;
	    time: number;
	    hostname: string;
	    kind: string;
	    tags: string[];
	    sizeBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new Snapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.shortId = source["shortId"];
	        this.time = source["time"];
	        this.hostname = source["hostname"];
	        this.kind = source["kind"];
	        this.tags = source["tags"];
	        this.sizeBytes = source["sizeBytes"];
	    }
	}
	export class TargetView {
	    kind: string;
	    name: string;
	    localPath: string;
	    accountId: string;
	    bucket: string;
	    prefix: string;
	    accessKeyId: string;
	    hasSecret: boolean;
	    endpoint: string;
	
	    static createFrom(source: any = {}) {
	        return new TargetView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.localPath = source["localPath"];
	        this.accountId = source["accountId"];
	        this.bucket = source["bucket"];
	        this.prefix = source["prefix"];
	        this.accessKeyId = source["accessKeyId"];
	        this.hasSecret = source["hasSecret"];
	        this.endpoint = source["endpoint"];
	    }
	}
	export class State {
	    enabled: boolean;
	    intervalHours: number;
	    target?: TargetView;
	    deviceId: string;
	    deviceName: string;
	    restic: ResticInfo;
	    lastSuccessAt: number;
	    nextRunAt: number;
	    lastTestAt: number;
	    lastTestError: string;
	    retentionCount: number;
	    runs: Run[];
	    active?: ActiveTask;
	    scope: ScopeCategory[];
	
	    static createFrom(source: any = {}) {
	        return new State(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.intervalHours = source["intervalHours"];
	        this.target = this.convertValues(source["target"], TargetView);
	        this.deviceId = source["deviceId"];
	        this.deviceName = source["deviceName"];
	        this.restic = this.convertValues(source["restic"], ResticInfo);
	        this.lastSuccessAt = source["lastSuccessAt"];
	        this.nextRunAt = source["nextRunAt"];
	        this.lastTestAt = source["lastTestAt"];
	        this.lastTestError = source["lastTestError"];
	        this.retentionCount = source["retentionCount"];
	        this.runs = this.convertValues(source["runs"], Run);
	        this.active = this.convertValues(source["active"], ActiveTask);
	        this.scope = this.convertValues(source["scope"], ScopeCategory);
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
	export class TargetInput {
	    kind: string;
	    name: string;
	    localPath: string;
	    accountId: string;
	    bucket: string;
	    prefix: string;
	    accessKeyId: string;
	    secretAccessKey: string;
	
	    static createFrom(source: any = {}) {
	        return new TargetInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.localPath = source["localPath"];
	        this.accountId = source["accountId"];
	        this.bucket = source["bucket"];
	        this.prefix = source["prefix"];
	        this.accessKeyId = source["accessKeyId"];
	        this.secretAccessKey = source["secretAccessKey"];
	    }
	}
	
	export class TestResult {
	    ok: boolean;
	    latencyMs: number;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new TestResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.latencyMs = source["latencyMs"];
	        this.error = source["error"];
	    }
	}

}

export namespace cloud {
	
	export class ConnectionInput {
	    id: number;
	    name: string;
	    kind: string;
	    endpoint: string;
	    webUrl: string;
	    username: string;
	    password: string;
	    clearPassword: boolean;
	    rootPath: string;
	    verifyTls: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ConnectionInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.endpoint = source["endpoint"];
	        this.webUrl = source["webUrl"];
	        this.username = source["username"];
	        this.password = source["password"];
	        this.clearPassword = source["clearPassword"];
	        this.rootPath = source["rootPath"];
	        this.verifyTls = source["verifyTls"];
	    }
	}
	export class ConnectionView {
	    id: number;
	    name: string;
	    kind: string;
	    endpoint: string;
	    webUrl: string;
	    username: string;
	    rootPath: string;
	    verifyTls: boolean;
	    enabled: boolean;
	    disabledAt: number;
	    hasPassword: boolean;
	    online: boolean;
	    lastError: string;
	    lastOkAt: number;
	    videoCount: number;
	
	    static createFrom(source: any = {}) {
	        return new ConnectionView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.endpoint = source["endpoint"];
	        this.webUrl = source["webUrl"];
	        this.username = source["username"];
	        this.rootPath = source["rootPath"];
	        this.verifyTls = source["verifyTls"];
	        this.enabled = source["enabled"];
	        this.disabledAt = source["disabledAt"];
	        this.hasPassword = source["hasPassword"];
	        this.online = source["online"];
	        this.lastError = source["lastError"];
	        this.lastOkAt = source["lastOkAt"];
	        this.videoCount = source["videoCount"];
	    }
	}
	export class Entry {
	    name: string;
	    path: string;
	    isDir: boolean;
	    size: number;
	    modified: number;
	    contentType: string;
	
	    static createFrom(source: any = {}) {
	        return new Entry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.isDir = source["isDir"];
	        this.size = source["size"];
	        this.modified = source["modified"];
	        this.contentType = source["contentType"];
	    }
	}
	export class TestResult {
	    ok: boolean;
	    latencyMs: number;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new TestResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.latencyMs = source["latencyMs"];
	        this.error = source["error"];
	    }
	}

}

export namespace jav {
	
	export class ActorFillStatus {
	    total: number;
	    queued: number;
	    running: number;
	    succeeded: number;
	    notFound: number;
	    failed: number;
	    current?: string;
	    active: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ActorFillStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.total = source["total"];
	        this.queued = source["queued"];
	        this.running = source["running"];
	        this.succeeded = source["succeeded"];
	        this.notFound = source["notFound"];
	        this.failed = source["failed"];
	        this.current = source["current"];
	        this.active = source["active"];
	    }
	}
	export class ActorProfile {
	    name: string;
	    provider?: string;
	    starId?: string;
	    avatarUrl?: string;
	    avatarPath?: string;
	    birthday?: string;
	    heightCm?: number;
	    bustCm?: number;
	    cup?: string;
	    waistCm?: number;
	    hipCm?: number;
	    bloodType?: string;
	    hometown?: string;
	    hobby?: string;
	    movieCount?: number;
	    lastReleaseUnix?: number;
	    aliases?: string[];
	    fetchedAt?: number;
	
	    static createFrom(source: any = {}) {
	        return new ActorProfile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.provider = source["provider"];
	        this.starId = source["starId"];
	        this.avatarUrl = source["avatarUrl"];
	        this.avatarPath = source["avatarPath"];
	        this.birthday = source["birthday"];
	        this.heightCm = source["heightCm"];
	        this.bustCm = source["bustCm"];
	        this.cup = source["cup"];
	        this.waistCm = source["waistCm"];
	        this.hipCm = source["hipCm"];
	        this.bloodType = source["bloodType"];
	        this.hometown = source["hometown"];
	        this.hobby = source["hobby"];
	        this.movieCount = source["movieCount"];
	        this.lastReleaseUnix = source["lastReleaseUnix"];
	        this.aliases = source["aliases"];
	        this.fetchedAt = source["fetchedAt"];
	    }
	}
	export class ActorSummary {
	    name: string;
	    count: number;
	    aliases?: string[];
	    profile?: ActorProfile;
	
	    static createFrom(source: any = {}) {
	        return new ActorSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.count = source["count"];
	        this.aliases = source["aliases"];
	        this.profile = this.convertValues(source["profile"], ActorProfile);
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
	export class Detail {
	    videoId: number;
	    code: string;
	    title: string;
	    titleZh: string;
	    titleZhStatus: string;
	    titleZhError: string;
	    studio: string;
	    series: string;
	    releaseUnix?: number;
	    durationMin?: number;
	    isUncensored?: boolean;
	    actors: string[];
	    tags: string[];
	    coverUrl: string;
	    coverStatus: string;
	    provider: string;
	    codeSource: string;
	    overrideMode: string;
	    scrapeStatus: string;
	    attempts: number;
	    lastError: string;
	    nextRetryAt?: number;
	    fetchedAt?: number;
	    errorCode: string;
	    errorAt?: number;
	
	    static createFrom(source: any = {}) {
	        return new Detail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.videoId = source["videoId"];
	        this.code = source["code"];
	        this.title = source["title"];
	        this.titleZh = source["titleZh"];
	        this.titleZhStatus = source["titleZhStatus"];
	        this.titleZhError = source["titleZhError"];
	        this.studio = source["studio"];
	        this.series = source["series"];
	        this.releaseUnix = source["releaseUnix"];
	        this.durationMin = source["durationMin"];
	        this.isUncensored = source["isUncensored"];
	        this.actors = source["actors"];
	        this.tags = source["tags"];
	        this.coverUrl = source["coverUrl"];
	        this.coverStatus = source["coverStatus"];
	        this.provider = source["provider"];
	        this.codeSource = source["codeSource"];
	        this.overrideMode = source["overrideMode"];
	        this.scrapeStatus = source["scrapeStatus"];
	        this.attempts = source["attempts"];
	        this.lastError = source["lastError"];
	        this.nextRetryAt = source["nextRetryAt"];
	        this.fetchedAt = source["fetchedAt"];
	        this.errorCode = source["errorCode"];
	        this.errorAt = source["errorAt"];
	    }
	}
	export class DuplicateGroup {
	    key: string;
	    code: string;
	    part: string;
	    tier: string;
	    ignored: boolean;
	    videos: video.Video[];
	
	    static createFrom(source: any = {}) {
	        return new DuplicateGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.code = source["code"];
	        this.part = source["part"];
	        this.tier = source["tier"];
	        this.ignored = source["ignored"];
	        this.videos = this.convertValues(source["videos"], video.Video);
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
	export class JavCodeMatch {
	    code: string;
	    videoId: number;
	    inTrash: boolean;
	    fileName: string;
	    label: string;
	    javCode: string;
	    width: number;
	    height: number;
	    fileSize: number;
	    actors: string[];
	    coverPath: string;
	    sourceName: string;
	    volumeOffline: boolean;
	    status: string;
	    createdAt: number;
	
	    static createFrom(source: any = {}) {
	        return new JavCodeMatch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.videoId = source["videoId"];
	        this.inTrash = source["inTrash"];
	        this.fileName = source["fileName"];
	        this.label = source["label"];
	        this.javCode = source["javCode"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.fileSize = source["fileSize"];
	        this.actors = source["actors"];
	        this.coverPath = source["coverPath"];
	        this.sourceName = source["sourceName"];
	        this.volumeOffline = source["volumeOffline"];
	        this.status = source["status"];
	        this.createdAt = source["createdAt"];
	    }
	}
	export class JavCodeCheck {
	    code: string;
	    matches: JavCodeMatch[];
	
	    static createFrom(source: any = {}) {
	        return new JavCodeCheck(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.matches = this.convertValues(source["matches"], JavCodeMatch);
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
	
	export class Task {
	    id: number;
	    videoId: number;
	    status: string;
	    force: boolean;
	    attempts: number;
	    maxAttempts: number;
	    nextRetryAt?: number;
	    leaseUntil?: number;
	    errorCode: string;
	    lastError: string;
	    errorAt?: number;
	    createdAt: number;
	    updatedAt: number;
	    startedAt?: number;
	    finishedAt?: number;
	
	    static createFrom(source: any = {}) {
	        return new Task(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.videoId = source["videoId"];
	        this.status = source["status"];
	        this.force = source["force"];
	        this.attempts = source["attempts"];
	        this.maxAttempts = source["maxAttempts"];
	        this.nextRetryAt = source["nextRetryAt"];
	        this.leaseUntil = source["leaseUntil"];
	        this.errorCode = source["errorCode"];
	        this.lastError = source["lastError"];
	        this.errorAt = source["errorAt"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	    }
	}
	export class TaskOverview {
	    id: number;
	    videoId: number;
	    status: string;
	    force: boolean;
	    attempts: number;
	    maxAttempts: number;
	    nextRetryAt?: number;
	    leaseUntil?: number;
	    errorCode: string;
	    lastError: string;
	    errorAt?: number;
	    createdAt: number;
	    updatedAt: number;
	    startedAt?: number;
	    finishedAt?: number;
	    category: string;
	    video: video.Video;
	
	    static createFrom(source: any = {}) {
	        return new TaskOverview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.videoId = source["videoId"];
	        this.status = source["status"];
	        this.force = source["force"];
	        this.attempts = source["attempts"];
	        this.maxAttempts = source["maxAttempts"];
	        this.nextRetryAt = source["nextRetryAt"];
	        this.leaseUntil = source["leaseUntil"];
	        this.errorCode = source["errorCode"];
	        this.lastError = source["lastError"];
	        this.errorAt = source["errorAt"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	        this.category = source["category"];
	        this.video = this.convertValues(source["video"], video.Video);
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

export namespace javdb {
	
	export class Comment {
	    author: string;
	    content: string;
	    usefulCount: number;
	    postedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new Comment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.author = source["author"];
	        this.content = source["content"];
	        this.usefulCount = source["usefulCount"];
	        this.postedAt = source["postedAt"];
	    }
	}
	export class Snapshot {
	    videoId: number;
	    code: string;
	    rating: number;
	    ratingCount: number;
	    ratingSyncedAt: number;
	    syncStatus: string;
	    waiting: boolean;
	    commentsStatus: string;
	    commentsSyncedAt: number;
	    candidatesChecked: number;
	    llmUsed: boolean;
	    llmFallback: boolean;
	    errorCode: string;
	    errorMessage: string;
	    comments: Comment[];
	    requestedAt: number;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new Snapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.videoId = source["videoId"];
	        this.code = source["code"];
	        this.rating = source["rating"];
	        this.ratingCount = source["ratingCount"];
	        this.ratingSyncedAt = source["ratingSyncedAt"];
	        this.syncStatus = source["syncStatus"];
	        this.waiting = source["waiting"];
	        this.commentsStatus = source["commentsStatus"];
	        this.commentsSyncedAt = source["commentsSyncedAt"];
	        this.candidatesChecked = source["candidatesChecked"];
	        this.llmUsed = source["llmUsed"];
	        this.llmFallback = source["llmFallback"];
	        this.errorCode = source["errorCode"];
	        this.errorMessage = source["errorMessage"];
	        this.comments = this.convertValues(source["comments"], Comment);
	        this.requestedAt = source["requestedAt"];
	        this.updatedAt = source["updatedAt"];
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
	
	export class JavDBExtensionInfo {
	    endpoint: string;
	    pairingToken: string;
	    paired: boolean;
	    connected: boolean;
	    loggedIn: boolean;
	    lastSeenAt: number;
	    version: string;
	    ratedCount: number;
	    totalCount: number;
	    waitingCount: number;
	
	    static createFrom(source: any = {}) {
	        return new JavDBExtensionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.endpoint = source["endpoint"];
	        this.pairingToken = source["pairingToken"];
	        this.paired = source["paired"];
	        this.connected = source["connected"];
	        this.loggedIn = source["loggedIn"];
	        this.lastSeenAt = source["lastSeenAt"];
	        this.version = source["version"];
	        this.ratedCount = source["ratedCount"];
	        this.totalCount = source["totalCount"];
	        this.waitingCount = source["waitingCount"];
	    }
	}
	export class JavDBSettings {
	    ratingsEnabled: boolean;
	    commentsEnabled: boolean;
	    backgroundSync: boolean;
	    ruleFilterEnabled: boolean;
	    llmReviewEnabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new JavDBSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ratingsEnabled = source["ratingsEnabled"];
	        this.commentsEnabled = source["commentsEnabled"];
	        this.backgroundSync = source["backgroundSync"];
	        this.ruleFilterEnabled = source["ruleFilterEnabled"];
	        this.llmReviewEnabled = source["llmReviewEnabled"];
	    }
	}
	export class LLMSettings {
	    provider: string;
	    baseUrl: string;
	    model: string;
	    hasApiKey: boolean;
	    resumeMissing: boolean;
	    titleTranslation: boolean;
	    subtitlePolish: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LLMSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.baseUrl = source["baseUrl"];
	        this.model = source["model"];
	        this.hasApiKey = source["hasApiKey"];
	        this.resumeMissing = source["resumeMissing"];
	        this.titleTranslation = source["titleTranslation"];
	        this.subtitlePolish = source["subtitlePolish"];
	    }
	}
	export class LLMSettingsInput {
	    provider: string;
	    baseUrl: string;
	    model: string;
	    apiKey: string;
	    resumeMissing: boolean;
	    titleTranslation: boolean;
	    subtitlePolish: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LLMSettingsInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.baseUrl = source["baseUrl"];
	        this.model = source["model"];
	        this.apiKey = source["apiKey"];
	        this.resumeMissing = source["resumeMissing"];
	        this.titleTranslation = source["titleTranslation"];
	        this.subtitlePolish = source["subtitlePolish"];
	    }
	}
	export class ScrapeSiteStatus {
	    id: string;
	    name: string;
	    host: string;
	    reachable: boolean;
	    statusCode: number;
	    latencyMs: number;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new ScrapeSiteStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.host = source["host"];
	        this.reachable = source["reachable"];
	        this.statusCode = source["statusCode"];
	        this.latencyMs = source["latencyMs"];
	        this.error = source["error"];
	    }
	}
	export class ScrapeProxyRoute {
	    kind: string;
	    address: string;
	
	    static createFrom(source: any = {}) {
	        return new ScrapeProxyRoute(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.address = source["address"];
	    }
	}
	export class ScrapeConnectivity {
	    proxy: ScrapeProxyRoute;
	    sites: ScrapeSiteStatus[];
	
	    static createFrom(source: any = {}) {
	        return new ScrapeConnectivity(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.proxy = this.convertValues(source["proxy"], ScrapeProxyRoute);
	        this.sites = this.convertValues(source["sites"], ScrapeSiteStatus);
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

export namespace playlist {
	
	export class Playlist {
	    id: number;
	    name: string;
	    builtIn: boolean;
	    count: number;
	    createdAt: number;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new Playlist(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.builtIn = source["builtIn"];
	        this.count = source["count"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}

}

export namespace server {
	
	export class Server {
	
	
	    static createFrom(source: any = {}) {
	        return new Server(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	
	    }
	}
	export class StartInfo {
	    running: boolean;
	    urls: string[];
	    local: string;
	    port: number;
	    key?: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new StartInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.running = source["running"];
	        this.urls = source["urls"];
	        this.local = source["local"];
	        this.port = source["port"];
	        this.key = source["key"];
	        this.error = source["error"];
	    }
	}

}

export namespace settings {
	
	export class Store {
	
	
	    static createFrom(source: any = {}) {
	        return new Store(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	
	    }
	}

}

export namespace subtitle {
	
	export class Config {
	    pythonPath: string;
	    modelId: string;
	    modelDir: string;
	    device: string;
	    computeType: string;
	    language: string;
	    translateZh: boolean;
	    writeSidecar: boolean;
	    style: string;
	    downloadSource: string;
	    concurrency: number;
	
	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pythonPath = source["pythonPath"];
	        this.modelId = source["modelId"];
	        this.modelDir = source["modelDir"];
	        this.device = source["device"];
	        this.computeType = source["computeType"];
	        this.language = source["language"];
	        this.translateZh = source["translateZh"];
	        this.writeSidecar = source["writeSidecar"];
	        this.style = source["style"];
	        this.downloadSource = source["downloadSource"];
	        this.concurrency = source["concurrency"];
	    }
	}
	export class DownloadState {
	    modelId: string;
	    status: string;
	    progress: number;
	    downloadedBytes: number;
	    totalBytes: number;
	    currentFile?: string;
	    source?: string;
	    error?: string;
	    updatedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new DownloadState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.modelId = source["modelId"];
	        this.status = source["status"];
	        this.progress = source["progress"];
	        this.downloadedBytes = source["downloadedBytes"];
	        this.totalBytes = source["totalBytes"];
	        this.currentFile = source["currentFile"];
	        this.source = source["source"];
	        this.error = source["error"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class EnvironmentStatus {
	    pythonPath: string;
	    source?: string;
	    available: boolean;
	    version?: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new EnvironmentStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pythonPath = source["pythonPath"];
	        this.source = source["source"];
	        this.available = source["available"];
	        this.version = source["version"];
	        this.error = source["error"];
	    }
	}
	export class ModelStatus {
	    id: string;
	    label: string;
	    description: string;
	    sizeBytes: number;
	    recommended: boolean;
	    installed: boolean;
	    path: string;
	    download: DownloadState;
	
	    static createFrom(source: any = {}) {
	        return new ModelStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.description = source["description"];
	        this.sizeBytes = source["sizeBytes"];
	        this.recommended = source["recommended"];
	        this.installed = source["installed"];
	        this.path = source["path"];
	        this.download = this.convertValues(source["download"], DownloadState);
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
	export class Record {
	    videoId: number;
	    status: string;
	    language: string;
	    hasJa: boolean;
	    hasZh: boolean;
	    hasAss: boolean;
	    durationMs: number;
	    segmentCount: number;
	    jaPath?: string;
	    zhPath?: string;
	    sidecarFiles?: string[];
	    sourceSize?: number;
	    sourceMtime?: number;
	    asrModel?: string;
	    asrVersion?: string;
	    llmModel?: string;
	    promptVersion?: string;
	    progress: number;
	    step?: string;
	    message?: string;
	    error?: string;
	    createdAt: number;
	    updatedAt: number;
	    finishedAt?: number;
	
	    static createFrom(source: any = {}) {
	        return new Record(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.videoId = source["videoId"];
	        this.status = source["status"];
	        this.language = source["language"];
	        this.hasJa = source["hasJa"];
	        this.hasZh = source["hasZh"];
	        this.hasAss = source["hasAss"];
	        this.durationMs = source["durationMs"];
	        this.segmentCount = source["segmentCount"];
	        this.jaPath = source["jaPath"];
	        this.zhPath = source["zhPath"];
	        this.sidecarFiles = source["sidecarFiles"];
	        this.sourceSize = source["sourceSize"];
	        this.sourceMtime = source["sourceMtime"];
	        this.asrModel = source["asrModel"];
	        this.asrVersion = source["asrVersion"];
	        this.llmModel = source["llmModel"];
	        this.promptVersion = source["promptVersion"];
	        this.progress = source["progress"];
	        this.step = source["step"];
	        this.message = source["message"];
	        this.error = source["error"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.finishedAt = source["finishedAt"];
	    }
	}

}

export namespace tasks {
	
	export class Attempt {
	    id: number;
	    taskId: number;
	    number: number;
	    state: string;
	    errorCode?: string;
	    error?: string;
	    message?: string;
	    startedAt: number;
	    finishedAt?: number;
	
	    static createFrom(source: any = {}) {
	        return new Attempt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.taskId = source["taskId"];
	        this.number = source["number"];
	        this.state = source["state"];
	        this.errorCode = source["errorCode"];
	        this.error = source["error"];
	        this.message = source["message"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	    }
	}
	export class Progress {
	    done: number;
	    total: number;
	    failed: number;
	    unit?: string;
	    current?: string;
	    message?: string;
	
	    static createFrom(source: any = {}) {
	        return new Progress(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.done = source["done"];
	        this.total = source["total"];
	        this.failed = source["failed"];
	        this.unit = source["unit"];
	        this.current = source["current"];
	        this.message = source["message"];
	    }
	}
	export class Query {
	    types?: string[];
	    states?: string[];
	    outcomes?: string[];
	    triggers?: string[];
	    statuses?: string[];
	    retryable?: boolean;
	    videoIds?: number[];
	    keyword?: string;
	    sort?: string;
	    limit?: number;
	    offset?: number;
	
	    static createFrom(source: any = {}) {
	        return new Query(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.types = source["types"];
	        this.states = source["states"];
	        this.outcomes = source["outcomes"];
	        this.triggers = source["triggers"];
	        this.statuses = source["statuses"];
	        this.retryable = source["retryable"];
	        this.videoIds = source["videoIds"];
	        this.keyword = source["keyword"];
	        this.sort = source["sort"];
	        this.limit = source["limit"];
	        this.offset = source["offset"];
	    }
	}
	export class Task {
	    id: number;
	    type: string;
	    title: string;
	    description?: string;
	    subjectKind?: string;
	    subjectId?: string;
	    subjectTitle?: string;
	    videoId?: number;
	    trigger: string;
	    priority: number;
	    executor: string;
	    state: string;
	    outcome?: string;
	    progress: Progress;
	    attempts: number;
	    maxAttempts: number;
	    nextAttemptAt?: number;
	    startedAt?: number;
	    finishedAt?: number;
	    createdAt: number;
	    updatedAt: number;
	    errorCode?: string;
	    error?: string;
	    batchId?: string;
	    retryOf?: number;
	
	    static createFrom(source: any = {}) {
	        return new Task(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.type = source["type"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.subjectKind = source["subjectKind"];
	        this.subjectId = source["subjectId"];
	        this.subjectTitle = source["subjectTitle"];
	        this.videoId = source["videoId"];
	        this.trigger = source["trigger"];
	        this.priority = source["priority"];
	        this.executor = source["executor"];
	        this.state = source["state"];
	        this.outcome = source["outcome"];
	        this.progress = this.convertValues(source["progress"], Progress);
	        this.attempts = source["attempts"];
	        this.maxAttempts = source["maxAttempts"];
	        this.nextAttemptAt = source["nextAttemptAt"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.errorCode = source["errorCode"];
	        this.error = source["error"];
	        this.batchId = source["batchId"];
	        this.retryOf = source["retryOf"];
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
	export class WorkItem {
	    id: number;
	    taskId: number;
	    attemptId: number;
	    key: string;
	    state: string;
	    attempts: number;
	    nextRunAt?: number;
	    result?: string;
	    error?: string;
	    createdAt: number;
	    updatedAt: number;
	    finishedAt?: number;
	
	    static createFrom(source: any = {}) {
	        return new WorkItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.taskId = source["taskId"];
	        this.attemptId = source["attemptId"];
	        this.key = source["key"];
	        this.state = source["state"];
	        this.attempts = source["attempts"];
	        this.nextRunAt = source["nextRunAt"];
	        this.result = source["result"];
	        this.error = source["error"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.finishedAt = source["finishedAt"];
	    }
	}

}

export namespace video {
	
	export class AddVideoResult {
	    path: string;
	    success: boolean;
	    videoId?: number;
	    error?: string;
	    relocated?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AddVideoResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.success = source["success"];
	        this.videoId = source["videoId"];
	        this.error = source["error"];
	        this.relocated = source["relocated"];
	    }
	}
	export class Video {
	    id: number;
	    path: string;
	    fileName: string;
	    fileSize: number;
	    durationMs: number;
	    width: number;
	    height: number;
	    frameRate: number;
	    bitrate: number;
	    videoCodec: string;
	    audioCodec: string;
	    thumbnailPath: string;
	    createdAt: number;
	    updatedAt: number;
	    lastOpenedAt: number;
	    watchLaterAt: number;
	    status: string;
	    volumeOffline: boolean;
	    volumeRoot: string;
	    title: string;
	    notes: string;
	    javCode: string;
	    collectionCode: string;
	    collectionPart: string;
	    javTitle: string;
	    javTitleZh: string;
	    actors: string[];
	    tags: string[];
	    javdbRating: number;
	    javdbRatingCount: number;
	    mosaicRestored: boolean;
	    customCoverAt: number;
	    likeCount: number;
	    coverSource: string;
	    scrapedCoverPath: string;
	    allowScrapedCover: boolean;
	    contentHash: string;
	    hashVersion: number;
	    sourceId: number;
	    remotePath: string;
	    sourceName: string;
	    sourceOffline: boolean;
	    sourceEnabled: boolean;
	    backedUp: boolean;
	    hasZh: boolean;
	    cloudUrl: string;
	    deletedAt: number;
	    deleteReason: string;
	    archiveSourceName: string;
	
	    static createFrom(source: any = {}) {
	        return new Video(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.fileName = source["fileName"];
	        this.fileSize = source["fileSize"];
	        this.durationMs = source["durationMs"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.frameRate = source["frameRate"];
	        this.bitrate = source["bitrate"];
	        this.videoCodec = source["videoCodec"];
	        this.audioCodec = source["audioCodec"];
	        this.thumbnailPath = source["thumbnailPath"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.lastOpenedAt = source["lastOpenedAt"];
	        this.watchLaterAt = source["watchLaterAt"];
	        this.status = source["status"];
	        this.volumeOffline = source["volumeOffline"];
	        this.volumeRoot = source["volumeRoot"];
	        this.title = source["title"];
	        this.notes = source["notes"];
	        this.javCode = source["javCode"];
	        this.collectionCode = source["collectionCode"];
	        this.collectionPart = source["collectionPart"];
	        this.javTitle = source["javTitle"];
	        this.javTitleZh = source["javTitleZh"];
	        this.actors = source["actors"];
	        this.tags = source["tags"];
	        this.javdbRating = source["javdbRating"];
	        this.javdbRatingCount = source["javdbRatingCount"];
	        this.mosaicRestored = source["mosaicRestored"];
	        this.customCoverAt = source["customCoverAt"];
	        this.likeCount = source["likeCount"];
	        this.coverSource = source["coverSource"];
	        this.scrapedCoverPath = source["scrapedCoverPath"];
	        this.allowScrapedCover = source["allowScrapedCover"];
	        this.contentHash = source["contentHash"];
	        this.hashVersion = source["hashVersion"];
	        this.sourceId = source["sourceId"];
	        this.remotePath = source["remotePath"];
	        this.sourceName = source["sourceName"];
	        this.sourceOffline = source["sourceOffline"];
	        this.sourceEnabled = source["sourceEnabled"];
	        this.backedUp = source["backedUp"];
	        this.hasZh = source["hasZh"];
	        this.cloudUrl = source["cloudUrl"];
	        this.deletedAt = source["deletedAt"];
	        this.deleteReason = source["deleteReason"];
	        this.archiveSourceName = source["archiveSourceName"];
	    }
	}
	export class ContentDuplicateMember {
	    video: Video;
	    missing: boolean;
	    volumeOffline: boolean;
	    needsReverify: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ContentDuplicateMember(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.video = this.convertValues(source["video"], Video);
	        this.missing = source["missing"];
	        this.volumeOffline = source["volumeOffline"];
	        this.needsReverify = source["needsReverify"];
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
	export class ContentDuplicateGroup {
	    hash: string;
	    members: ContentDuplicateMember[];
	    totalBytes: number;
	    reclaimableBytes: number;
	    ignored: boolean;
	    confirmed: boolean;
	    refuted: boolean;
	    confirming: boolean;
	    needsReverify: boolean;
	    missing: number;
	
	    static createFrom(source: any = {}) {
	        return new ContentDuplicateGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hash = source["hash"];
	        this.members = this.convertValues(source["members"], ContentDuplicateMember);
	        this.totalBytes = source["totalBytes"];
	        this.reclaimableBytes = source["reclaimableBytes"];
	        this.ignored = source["ignored"];
	        this.confirmed = source["confirmed"];
	        this.refuted = source["refuted"];
	        this.confirming = source["confirming"];
	        this.needsReverify = source["needsReverify"];
	        this.missing = source["missing"];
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
	
	export class ContentScanStatus {
	    running: boolean;
	    phase: string;
	    examined: number;
	    examineTotal: number;
	    total: number;
	    done: number;
	    hashed: number;
	    skipped: number;
	    failed: number;
	    startedAt: number;
	    finishedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new ContentScanStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.running = source["running"];
	        this.phase = source["phase"];
	        this.examined = source["examined"];
	        this.examineTotal = source["examineTotal"];
	        this.total = source["total"];
	        this.done = source["done"];
	        this.hashed = source["hashed"];
	        this.skipped = source["skipped"];
	        this.failed = source["failed"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	    }
	}
	export class FileScanStatus {
	    running: boolean;
	    total: number;
	    checked: number;
	    removed: number;
	    skipped: number;
	    revived: number;
	    offline: number;
	    remote: number;
	    error: string;
	    startedAt: number;
	    finishedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new FileScanStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.running = source["running"];
	        this.total = source["total"];
	        this.checked = source["checked"];
	        this.removed = source["removed"];
	        this.skipped = source["skipped"];
	        this.revived = source["revived"];
	        this.offline = source["offline"];
	        this.remote = source["remote"];
	        this.error = source["error"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	    }
	}
	export class FingerprintState {
	    Size: number;
	    Mtime: number;
	    At: number;
	    Error: string;
	    FullHash: string;
	    FullHashAt: number;
	
	    static createFrom(source: any = {}) {
	        return new FingerprintState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Size = source["Size"];
	        this.Mtime = source["Mtime"];
	        this.At = source["At"];
	        this.Error = source["Error"];
	        this.FullHash = source["FullHash"];
	        this.FullHashAt = source["FullHashAt"];
	    }
	}
	export class Highlight {
	    id: number;
	    videoId: number;
	    kind: string;
	    startMs: number;
	    endMs: number;
	    mediaPath: string;
	    status: string;
	    error: string;
	    interruptions?: number;
	    createdAt: number;
	    updatedAt: number;
	    finishedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new Highlight(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.videoId = source["videoId"];
	        this.kind = source["kind"];
	        this.startMs = source["startMs"];
	        this.endMs = source["endMs"];
	        this.mediaPath = source["mediaPath"];
	        this.status = source["status"];
	        this.error = source["error"];
	        this.interruptions = source["interruptions"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.finishedAt = source["finishedAt"];
	    }
	}
	export class HighlightPreview {
	    path: string;
	    kind: string;
	    startMs: number;
	    endMs: number;
	    bytes: number;
	    fps: number;
	
	    static createFrom(source: any = {}) {
	        return new HighlightPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.kind = source["kind"];
	        this.startMs = source["startMs"];
	        this.endMs = source["endMs"];
	        this.bytes = source["bytes"];
	        this.fps = source["fps"];
	    }
	}
	export class PreviewBatchState {
	    status: string;
	    auto: boolean;
	    total: number;
	    checked: number;
	    generated: number;
	    skipped: number;
	    failed: number;
	    currentVideoId?: number;
	    currentName?: string;
	    elapsedMs?: number;
	    etaMs?: number;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new PreviewBatchState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.auto = source["auto"];
	        this.total = source["total"];
	        this.checked = source["checked"];
	        this.generated = source["generated"];
	        this.skipped = source["skipped"];
	        this.failed = source["failed"];
	        this.currentVideoId = source["currentVideoId"];
	        this.currentName = source["currentName"];
	        this.elapsedMs = source["elapsedMs"];
	        this.etaMs = source["etaMs"];
	        this.error = source["error"];
	    }
	}
	export class PreviewState {
	    status: string;
	    mediaPath?: string;
	    updatedAt?: number;
	
	    static createFrom(source: any = {}) {
	        return new PreviewState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.mediaPath = source["mediaPath"];
	        this.updatedAt = source["updatedAt"];
	    }
	}
	export class Service {
	
	
	    static createFrom(source: any = {}) {
	        return new Service(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	
	    }
	}
	
	export class VolumeChange {
	    root: string;
	    online: boolean;
	    changed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new VolumeChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.root = source["root"];
	        this.online = source["online"];
	        this.changed = source["changed"];
	    }
	}

}

export namespace watch {
	
	export class WatchedDir {
	    id: number;
	    path: string;
	    createdAt: number;
	    lastScanAt: number;
	
	    static createFrom(source: any = {}) {
	        return new WatchedDir(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.createdAt = source["createdAt"];
	        this.lastScanAt = source["lastScanAt"];
	    }
	}

}

