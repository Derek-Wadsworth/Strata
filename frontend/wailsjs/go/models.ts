export namespace api {
	
	export class GitPullResult {
	    queued: boolean;
	    root: string;
	    mode: string;
	
	    static createFrom(source: any = {}) {
	        return new GitPullResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.queued = source["queued"];
	        this.root = source["root"];
	        this.mode = source["mode"];
	    }
	}
	export class GitPushResult {
	    queued: boolean;
	    root: string;
	
	    static createFrom(source: any = {}) {
	        return new GitPushResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.queued = source["queued"];
	        this.root = source["root"];
	    }
	}
	export class HostCommentResult {
	    queued: boolean;
	    comment: host.MRComment;
	
	    static createFrom(source: any = {}) {
	        return new HostCommentResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.queued = source["queued"];
	        this.comment = this.convertValues(source["comment"], host.MRComment);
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
	export class HostMRList {
	    items: host.MergeRequest[];
	    cached: boolean;
	
	    static createFrom(source: any = {}) {
	        return new HostMRList(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], host.MergeRequest);
	        this.cached = source["cached"];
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

export namespace gitx {
	
	export class FileChange {
	    path: string;
	    code: string;
	    staged: boolean;
	    dirty: boolean;
	    added: number;
	    removed: number;
	    binary: boolean;
	    label: string;
	
	    static createFrom(source: any = {}) {
	        return new FileChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.code = source["code"];
	        this.staged = source["staged"];
	        this.dirty = source["dirty"];
	        this.added = source["added"];
	        this.removed = source["removed"];
	        this.binary = source["binary"];
	        this.label = source["label"];
	    }
	}

}

export namespace graph {
	
	export class Edge {
	    from: string;
	    to: string;
	    note: string;
	    // Go type: time
	    createdAt: any;
	
	    static createFrom(source: any = {}) {
	        return new Edge(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = source["from"];
	        this.to = source["to"];
	        this.note = source["note"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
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
	export class Node {
	    path: string;
	    name: string;
	    versionCount: number;
	    missing: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Node(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.name = source["name"];
	        this.versionCount = source["versionCount"];
	        this.missing = source["missing"];
	    }
	}
	export class Graph {
	    nodes: Node[];
	    edges: Edge[];
	
	    static createFrom(source: any = {}) {
	        return new Graph(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.nodes = this.convertValues(source["nodes"], Node);
	        this.edges = this.convertValues(source["edges"], Edge);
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

export namespace host {
	
	export class ActivityEvent {
	    id: number;
	    project: string;
	    kind: string;
	    actor: string;
	    summary: string;
	    ref?: string;
	    commitSha?: string;
	    // Go type: time
	    createdAt: any;
	
	    static createFrom(source: any = {}) {
	        return new ActivityEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.project = source["project"];
	        this.kind = source["kind"];
	        this.actor = source["actor"];
	        this.summary = source["summary"];
	        this.ref = source["ref"];
	        this.commitSha = source["commitSha"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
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
	export class ConflictHunk {
	    index: number;
	    target: string;
	    source: string;
	
	    static createFrom(source: any = {}) {
	        return new ConflictHunk(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.target = source["target"];
	        this.source = source["source"];
	    }
	}
	export class ConflictFile {
	    path: string;
	    kind: string;
	    reason?: string;
	    targetHasFile: boolean;
	    sourceHasFile: boolean;
	    hunks: ConflictHunk[];
	
	    static createFrom(source: any = {}) {
	        return new ConflictFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.kind = source["kind"];
	        this.reason = source["reason"];
	        this.targetHasFile = source["targetHasFile"];
	        this.sourceHasFile = source["sourceHasFile"];
	        this.hunks = this.convertValues(source["hunks"], ConflictHunk);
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
	
	export class ConflictReport {
	    source: string;
	    target: string;
	    clean: boolean;
	    files: ConflictFile[];
	
	    static createFrom(source: any = {}) {
	        return new ConflictReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.target = source["target"];
	        this.clean = source["clean"];
	        this.files = this.convertValues(source["files"], ConflictFile);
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
	export class HunkChoice {
	    choice: string;
	    text?: string;
	
	    static createFrom(source: any = {}) {
	        return new HunkChoice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.choice = source["choice"];
	        this.text = source["text"];
	    }
	}
	export class FileResolution {
	    path: string;
	    side?: string;
	    hunks?: HunkChoice[];
	
	    static createFrom(source: any = {}) {
	        return new FileResolution(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.side = source["side"];
	        this.hunks = this.convertValues(source["hunks"], HunkChoice);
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
	
	export class MRComment {
	    id: number;
	    clientId: string;
	    author: string;
	    body: string;
	    // Go type: time
	    createdAt: any;
	
	    static createFrom(source: any = {}) {
	        return new MRComment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.clientId = source["clientId"];
	        this.author = source["author"];
	        this.body = source["body"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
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
	export class MergeRequest {
	    number: number;
	    title: string;
	    description: string;
	    sourceBranch: string;
	    targetBranch: string;
	    state: string;
	    author: string;
	    mergeable: boolean;
	    mergeCommit: string;
	    // Go type: time
	    createdAt: any;
	    // Go type: time
	    updatedAt: any;
	
	    static createFrom(source: any = {}) {
	        return new MergeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.number = source["number"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.sourceBranch = source["sourceBranch"];
	        this.targetBranch = source["targetBranch"];
	        this.state = source["state"];
	        this.author = source["author"];
	        this.mergeable = source["mergeable"];
	        this.mergeCommit = source["mergeCommit"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
	        this.updatedAt = this.convertValues(source["updatedAt"], null);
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
	export class ResolveInput {
	    source: string;
	    target: string;
	    files: FileResolution[];
	
	    static createFrom(source: any = {}) {
	        return new ResolveInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.target = source["target"];
	        this.files = this.convertValues(source["files"], FileResolution);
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
	export class WorkflowRun {
	    id: number;
	    workflow: string;
	    event: string;
	    ref: string;
	    commitSha: string;
	    status: string;
	    required: boolean;
	    // Go type: time
	    startedAt?: any;
	    // Go type: time
	    finishedAt?: any;
	    // Go type: time
	    createdAt: any;
	
	    static createFrom(source: any = {}) {
	        return new WorkflowRun(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.workflow = source["workflow"];
	        this.event = source["event"];
	        this.ref = source["ref"];
	        this.commitSha = source["commitSha"];
	        this.status = source["status"];
	        this.required = source["required"];
	        this.startedAt = this.convertValues(source["startedAt"], null);
	        this.finishedAt = this.convertValues(source["finishedAt"], null);
	        this.createdAt = this.convertValues(source["createdAt"], null);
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

export namespace imagediff {
	
	export class Region {
	    id: number;
	    x: number;
	    y: number;
	    w: number;
	    h: number;
	    areaPct: number;
	    label: string;
	
	    static createFrom(source: any = {}) {
	        return new Region(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.x = source["x"];
	        this.y = source["y"];
	        this.w = source["w"];
	        this.h = source["h"];
	        this.areaPct = source["areaPct"];
	        this.label = source["label"];
	    }
	}
	export class Analysis {
	    widthA: number;
	    heightA: number;
	    widthB: number;
	    heightB: number;
	    width: number;
	    height: number;
	    formatA: string;
	    formatB: string;
	    dimensionMismatch: boolean;
	    analysisWidth: number;
	    analysisHeight: number;
	    scale: number;
	    sensitivity: number;
	    threshold: number;
	    changedPixels: number;
	    percentChanged: number;
	    regions: Region[];
	
	    static createFrom(source: any = {}) {
	        return new Analysis(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.widthA = source["widthA"];
	        this.heightA = source["heightA"];
	        this.widthB = source["widthB"];
	        this.heightB = source["heightB"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.formatA = source["formatA"];
	        this.formatB = source["formatB"];
	        this.dimensionMismatch = source["dimensionMismatch"];
	        this.analysisWidth = source["analysisWidth"];
	        this.analysisHeight = source["analysisHeight"];
	        this.scale = source["scale"];
	        this.sensitivity = source["sensitivity"];
	        this.threshold = source["threshold"];
	        this.changedPixels = source["changedPixels"];
	        this.percentChanged = source["percentChanged"];
	        this.regions = this.convertValues(source["regions"], Region);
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
	
	export class BranchInfo {
	    name: string;
	    fromVersion: number;
	    createdAt: string;
	    current: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BranchInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.fromVersion = source["fromVersion"];
	        this.createdAt = source["createdAt"];
	        this.current = source["current"];
	    }
	}
	export class DiffLineInfo {
	    op: string;
	    text: string;
	    oldNo: number;
	    newNo: number;
	
	    static createFrom(source: any = {}) {
	        return new DiffLineInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.op = source["op"];
	        this.text = source["text"];
	        this.oldNo = source["oldNo"];
	        this.newNo = source["newNo"];
	    }
	}
	export class DiffInfo {
	    path: string;
	    fromVer: number;
	    toVer: number;
	    kind: string;
	    plugin: string;
	    format: string;
	    sizeFrom: number;
	    sizeTo: number;
	    binary: boolean;
	    isImage: boolean;
	    linesAdded: number;
	    linesRemoved: number;
	    lines: DiffLineInfo[];
	
	    static createFrom(source: any = {}) {
	        return new DiffInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.fromVer = source["fromVer"];
	        this.toVer = source["toVer"];
	        this.kind = source["kind"];
	        this.plugin = source["plugin"];
	        this.format = source["format"];
	        this.sizeFrom = source["sizeFrom"];
	        this.sizeTo = source["sizeTo"];
	        this.binary = source["binary"];
	        this.isImage = source["isImage"];
	        this.linesAdded = source["linesAdded"];
	        this.linesRemoved = source["linesRemoved"];
	        this.lines = this.convertValues(source["lines"], DiffLineInfo);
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
	
	export class FileInfo {
	    path: string;
	    versionCount: number;
	    missing: boolean;
	    addedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new FileInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.versionCount = source["versionCount"];
	        this.missing = source["missing"];
	        this.addedAt = source["addedAt"];
	    }
	}
	export class GitRepoInfo {
	    id: number;
	    rootPath: string;
	    label: string;
	
	    static createFrom(source: any = {}) {
	        return new GitRepoInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.rootPath = source["rootPath"];
	        this.label = source["label"];
	    }
	}
	export class GitStatusInfo {
	    available: boolean;
	    linked: boolean;
	    root: string;
	    branch: string;
	    oid: string;
	    ahead: number;
	    behind: number;
	    dirty: number;
	    detached: boolean;
	    error: string;
	    files: gitx.FileChange[];
	
	    static createFrom(source: any = {}) {
	        return new GitStatusInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.linked = source["linked"];
	        this.root = source["root"];
	        this.branch = source["branch"];
	        this.oid = source["oid"];
	        this.ahead = source["ahead"];
	        this.behind = source["behind"];
	        this.dirty = source["dirty"];
	        this.detached = source["detached"];
	        this.error = source["error"];
	        this.files = this.convertValues(source["files"], gitx.FileChange);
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
	export class HostAccountInfo {
	    signedIn: boolean;
	    username: string;
	    displayName: string;
	    baseUrl: string;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new HostAccountInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.signedIn = source["signedIn"];
	        this.username = source["username"];
	        this.displayName = source["displayName"];
	        this.baseUrl = source["baseUrl"];
	        this.error = source["error"];
	    }
	}
	export class HostProjectInfo {
	    id: string;
	    name: string;
	    slug: string;
	    description: string;
	    cloneUrl: string;
	    defaultBranch: string;
	
	    static createFrom(source: any = {}) {
	        return new HostProjectInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.slug = source["slug"];
	        this.description = source["description"];
	        this.cloneUrl = source["cloneUrl"];
	        this.defaultBranch = source["defaultBranch"];
	    }
	}
	export class MediaInfo {
	    path: string;
	    version: number;
	    mime: string;
	    base64: string;
	    size: number;
	    isImage: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MediaInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.version = source["version"];
	        this.mime = source["mime"];
	        this.base64 = source["base64"];
	        this.size = source["size"];
	        this.isImage = source["isImage"];
	    }
	}
	export class OutboxItemInfo {
	    id: number;
	    kind: string;
	    payload: string;
	    createdAt: string;
	    attempts: number;
	    lastError: string;
	
	    static createFrom(source: any = {}) {
	        return new OutboxItemInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.payload = source["payload"];
	        this.createdAt = source["createdAt"];
	        this.attempts = source["attempts"];
	        this.lastError = source["lastError"];
	    }
	}
	export class PreviewInfo {
	    path: string;
	    version: number;
	    hash: string;
	    createdAt: string;
	    kind: string;
	    plugin: string;
	    format: string;
	    size: number;
	    textSample: string;
	    isImage: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PreviewInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.version = source["version"];
	        this.hash = source["hash"];
	        this.createdAt = source["createdAt"];
	        this.kind = source["kind"];
	        this.plugin = source["plugin"];
	        this.format = source["format"];
	        this.size = source["size"];
	        this.textSample = source["textSample"];
	        this.isImage = source["isImage"];
	    }
	}
	export class RestoreInfo {
	    path: string;
	    restoredVersion: number;
	    createdSafetyNet: boolean;
	    safetyVersionNum: number;
	
	    static createFrom(source: any = {}) {
	        return new RestoreInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.restoredVersion = source["restoredVersion"];
	        this.createdSafetyNet = source["createdSafetyNet"];
	        this.safetyVersionNum = source["safetyVersionNum"];
	    }
	}
	export class SnapshotSinceCommitInfo {
	    path: string;
	    version: number;
	    createdAt: string;
	    cause: string;
	    title: string;
	
	    static createFrom(source: any = {}) {
	        return new SnapshotSinceCommitInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.version = source["version"];
	        this.createdAt = source["createdAt"];
	        this.cause = source["cause"];
	        this.title = source["title"];
	    }
	}
	export class SyncStatusInfo {
	    online: boolean;
	    lastSynced: string;
	    outboxCount: number;
	    message: string;
	    lastError: string;
	
	    static createFrom(source: any = {}) {
	        return new SyncStatusInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.online = source["online"];
	        this.lastSynced = source["lastSynced"];
	        this.outboxCount = source["outboxCount"];
	        this.message = source["message"];
	        this.lastError = source["lastError"];
	    }
	}
	export class VersionInfo {
	    number: number;
	    createdAt: string;
	    size: number;
	    linesAdded?: number;
	    linesRemoved?: number;
	    branch: string;
	    baseCommit: string;
	    cause: string;
	    title: string;
	
	    static createFrom(source: any = {}) {
	        return new VersionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.number = source["number"];
	        this.createdAt = source["createdAt"];
	        this.size = source["size"];
	        this.linesAdded = source["linesAdded"];
	        this.linesRemoved = source["linesRemoved"];
	        this.branch = source["branch"];
	        this.baseCommit = source["baseCommit"];
	        this.cause = source["cause"];
	        this.title = source["title"];
	    }
	}

}

export namespace stats {
	
	export class Session {
	    // Go type: time
	    start: any;
	    // Go type: time
	    end: any;
	    saves: number;
	    minutes: number;
	
	    static createFrom(source: any = {}) {
	        return new Session(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.start = this.convertValues(source["start"], null);
	        this.end = this.convertValues(source["end"], null);
	        this.saves = source["saves"];
	        this.minutes = source["minutes"];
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
	export class FileActivity {
	    path: string;
	    name: string;
	    versions: number;
	
	    static createFrom(source: any = {}) {
	        return new FileActivity(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.name = source["name"];
	        this.versions = source["versions"];
	    }
	}
	export class SizePoint {
	    // Go type: time
	    at: any;
	    size: number;
	
	    static createFrom(source: any = {}) {
	        return new SizePoint(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.at = this.convertValues(source["at"], null);
	        this.size = source["size"];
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
	export class DayCount {
	    day: string;
	    count: number;
	
	    static createFrom(source: any = {}) {
	        return new DayCount(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.day = source["day"];
	        this.count = source["count"];
	    }
	}
	export class FileStats {
	    path: string;
	    name: string;
	    totalVersions: number;
	    // Go type: time
	    firstEdited: any;
	    // Go type: time
	    lastEdited: any;
	    linesAdded: number;
	    linesRemoved: number;
	    netGrowth: number;
	    editsPerDay: DayCount[];
	    sizeOverTime: SizePoint[];
	
	    static createFrom(source: any = {}) {
	        return new FileStats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.name = source["name"];
	        this.totalVersions = source["totalVersions"];
	        this.firstEdited = this.convertValues(source["firstEdited"], null);
	        this.lastEdited = this.convertValues(source["lastEdited"], null);
	        this.linesAdded = source["linesAdded"];
	        this.linesRemoved = source["linesRemoved"];
	        this.netGrowth = source["netGrowth"];
	        this.editsPerDay = this.convertValues(source["editsPerDay"], DayCount);
	        this.sizeOverTime = this.convertValues(source["sizeOverTime"], SizePoint);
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
	export class Dashboard {
	    totalFiles: number;
	    totalVersions: number;
	    linesAdded: number;
	    linesRemoved: number;
	    estimatedActiveMinutes: number;
	    sessionCount: number;
	    files: FileStats[];
	    mostActive: FileActivity[];
	    editsPerDay: DayCount[];
	    heatmap: DayCount[];
	    sessions: Session[];
	
	    static createFrom(source: any = {}) {
	        return new Dashboard(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.totalFiles = source["totalFiles"];
	        this.totalVersions = source["totalVersions"];
	        this.linesAdded = source["linesAdded"];
	        this.linesRemoved = source["linesRemoved"];
	        this.estimatedActiveMinutes = source["estimatedActiveMinutes"];
	        this.sessionCount = source["sessionCount"];
	        this.files = this.convertValues(source["files"], FileStats);
	        this.mostActive = this.convertValues(source["mostActive"], FileActivity);
	        this.editsPerDay = this.convertValues(source["editsPerDay"], DayCount);
	        this.heatmap = this.convertValues(source["heatmap"], DayCount);
	        this.sessions = this.convertValues(source["sessions"], Session);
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

export namespace tracker {
	
	export class GitCommitResult {
	    root: string;
	    oid: string;
	    branch: string;
	    message: string;
	    files: number;
	
	    static createFrom(source: any = {}) {
	        return new GitCommitResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.root = source["root"];
	        this.oid = source["oid"];
	        this.branch = source["branch"];
	        this.message = source["message"];
	        this.files = source["files"];
	    }
	}

}

