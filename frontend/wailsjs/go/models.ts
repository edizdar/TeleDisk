export namespace index {
	
	export class Stats {
	    files: number;
	    dirs: number;
	    bytes: number;
	    encrypted: number;
	
	    static createFrom(source: any = {}) {
	        return new Stats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.files = source["files"];
	        this.dirs = source["dirs"];
	        this.bytes = source["bytes"];
	        this.encrypted = source["encrypted"];
	    }
	}

}

export namespace main {
	
	export class DirectUploadState {
	    active: boolean;
	    totalFiles: number;
	    doneFiles: number;
	    skippedFiles: number;
	    currentFile: string;
	    currentDone: number;
	    currentTotal: number;
	
	    static createFrom(source: any = {}) {
	        return new DirectUploadState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.active = source["active"];
	        this.totalFiles = source["totalFiles"];
	        this.doneFiles = source["doneFiles"];
	        this.skippedFiles = source["skippedFiles"];
	        this.currentFile = source["currentFile"];
	        this.currentDone = source["currentDone"];
	        this.currentTotal = source["currentTotal"];
	    }
	}
	export class EncryptionInfo {
	    enabled: boolean;
	    hasKey: boolean;
	    encryptedFiles: number;
	
	    static createFrom(source: any = {}) {
	        return new EncryptionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.hasKey = source["hasKey"];
	        this.encryptedFiles = source["encryptedFiles"];
	    }
	}
	export class MountedInfo {
	    letter: string;
	    mode: string;
	    cacheMode?: string;
	
	    static createFrom(source: any = {}) {
	        return new MountedInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.letter = source["letter"];
	        this.mode = source["mode"];
	        this.cacheMode = source["cacheMode"];
	    }
	}
	export class QRState {
	    dataUrl: string;
	    expires: number;
	
	    static createFrom(source: any = {}) {
	        return new QRState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dataUrl = source["dataUrl"];
	        this.expires = source["expires"];
	    }
	}
	export class UpdateInfo {
	    available: boolean;
	    current: string;
	    latest: string;
	    url: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.current = source["current"];
	        this.latest = source["latest"];
	        this.url = source["url"];
	    }
	}
	export class AppState {
	    version: string;
	    update?: UpdateInfo;
	    status: string;
	    wizardDone: boolean;
	    lang: string;
	    hasApi: boolean;
	    apiId: string;
	    user?: telegram.UserInfo;
	    qr?: QRState;
	    channel: string;
	    mounted?: MountedInfo;
	    letter: string;
	    cacheDir: string;
	    cacheMode: string;
	    cacheSizeGB: number;
	    autoMount: boolean;
	    autoStart: boolean;
	    freeLetters: string[];
	    winfsp: boolean;
	    hasRclone: boolean;
	    encryption: EncryptionInfo;
	    stats: index.Stats;
	    activity: webdav.Activity[];
	    directUpload?: DirectUploadState;
	    logs: string[];
	    dataDir: string;
	
	    static createFrom(source: any = {}) {
	        return new AppState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.update = this.convertValues(source["update"], UpdateInfo);
	        this.status = source["status"];
	        this.wizardDone = source["wizardDone"];
	        this.lang = source["lang"];
	        this.hasApi = source["hasApi"];
	        this.apiId = source["apiId"];
	        this.user = this.convertValues(source["user"], telegram.UserInfo);
	        this.qr = this.convertValues(source["qr"], QRState);
	        this.channel = source["channel"];
	        this.mounted = this.convertValues(source["mounted"], MountedInfo);
	        this.letter = source["letter"];
	        this.cacheDir = source["cacheDir"];
	        this.cacheMode = source["cacheMode"];
	        this.cacheSizeGB = source["cacheSizeGB"];
	        this.autoMount = source["autoMount"];
	        this.autoStart = source["autoStart"];
	        this.freeLetters = source["freeLetters"];
	        this.winfsp = source["winfsp"];
	        this.hasRclone = source["hasRclone"];
	        this.encryption = this.convertValues(source["encryption"], EncryptionInfo);
	        this.stats = this.convertValues(source["stats"], index.Stats);
	        this.activity = this.convertValues(source["activity"], webdav.Activity);
	        this.directUpload = this.convertValues(source["directUpload"], DirectUploadState);
	        this.logs = source["logs"];
	        this.dataDir = source["dataDir"];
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

export namespace telegram {
	
	export class UserInfo {
	    id: number;
	    name: string;
	    username: string;
	    phone: string;
	
	    static createFrom(source: any = {}) {
	        return new UserInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.username = source["username"];
	        this.phone = source["phone"];
	    }
	}

}

export namespace webdav {
	
	export class Activity {
	    id: string;
	    type: string;
	    name: string;
	    done: number;
	    total: number;
	    started: number;
	
	    static createFrom(source: any = {}) {
	        return new Activity(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.type = source["type"];
	        this.name = source["name"];
	        this.done = source["done"];
	        this.total = source["total"];
	        this.started = source["started"];
	    }
	}

}

