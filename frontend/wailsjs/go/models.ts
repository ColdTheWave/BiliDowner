export namespace bilibili {
	
	export class Account {
	    mid: number;
	    name: string;
	    face: string;
	    isVip: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Account(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mid = source["mid"];
	        this.name = source["name"];
	        this.face = source["face"];
	        this.isVip = source["isVip"];
	    }
	}
	export class QRCode {
	    key: string;
	    image: string;
	
	    static createFrom(source: any = {}) {
	        return new QRCode(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.image = source["image"];
	    }
	}
	export class VideoBrief {
	    bvid: string;
	    title: string;
	    cover: string;
	    coverRaw: string;
	    duration: number;
	
	    static createFrom(source: any = {}) {
	        return new VideoBrief(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.bvid = source["bvid"];
	        this.title = source["title"];
	        this.cover = source["cover"];
	        this.coverRaw = source["coverRaw"];
	        this.duration = source["duration"];
	    }
	}

}

export namespace service {
	
	export class Content {
	    cover: boolean;
	    nfo: boolean;
	    danmakuXml: boolean;
	    danmakuAss: boolean;
	    subtitleSrt: boolean;
	    audioMp3: boolean;
	    audioAac: boolean;
	    videoSilent: boolean;
	    videoSound: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Content(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cover = source["cover"];
	        this.nfo = source["nfo"];
	        this.danmakuXml = source["danmakuXml"];
	        this.danmakuAss = source["danmakuAss"];
	        this.subtitleSrt = source["subtitleSrt"];
	        this.audioMp3 = source["audioMp3"];
	        this.audioAac = source["audioAac"];
	        this.videoSilent = source["videoSilent"];
	        this.videoSound = source["videoSound"];
	    }
	}
	export class FFmpegStatus {
	    ok: boolean;
	    version: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new FFmpegStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.version = source["version"];
	        this.message = source["message"];
	    }
	}
	export class Folder {
	    id: number;
	    name: string;
	    cover: string;
	    total: number;
	    kind: string;
	
	    static createFrom(source: any = {}) {
	        return new Folder(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.cover = source["cover"];
	        this.total = source["total"];
	        this.kind = source["kind"];
	    }
	}
	export class FormOption {
	    label: string;
	    value: string;
	
	    static createFrom(source: any = {}) {
	        return new FormOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.value = source["value"];
	    }
	}
	export class FormOptions {
	    qualities: FormOption[];
	    audios: FormOption[];
	    codecs: FormOption[];
	    contents: FormOption[];
	
	    static createFrom(source: any = {}) {
	        return new FormOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.qualities = this.convertValues(source["qualities"], FormOption);
	        this.audios = this.convertValues(source["audios"], FormOption);
	        this.codecs = this.convertValues(source["codecs"], FormOption);
	        this.contents = this.convertValues(source["contents"], FormOption);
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
	export class StreamInfo {
	    id: string;
	    quality: string;
	    size: number;
	    ext: string;
	    audio: string;
	
	    static createFrom(source: any = {}) {
	        return new StreamInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.quality = source["quality"];
	        this.size = source["size"];
	        this.ext = source["ext"];
	        this.audio = source["audio"];
	    }
	}
	export class Item {
	    id: string;
	    state: string;
	    url: string;
	    bvid: string;
	    aid: number;
	    title: string;
	    cover: string;
	    coverRaw: string;
	    owner: string;
	    duration: number;
	    pubDate: number;
	    desc: string;
	    streams: StreamInfo[];
	    streamId: string;
	    content: Content;
	    folder: string;
	    phase: string;
	    percent: number;
	    downloaded: number;
	    total: number;
	    speed: number;
	    eta: number;
	    message: string;
	    filePath: string;
	    error: string;
	    createdAt: number;
	
	    static createFrom(source: any = {}) {
	        return new Item(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.state = source["state"];
	        this.url = source["url"];
	        this.bvid = source["bvid"];
	        this.aid = source["aid"];
	        this.title = source["title"];
	        this.cover = source["cover"];
	        this.coverRaw = source["coverRaw"];
	        this.owner = source["owner"];
	        this.duration = source["duration"];
	        this.pubDate = source["pubDate"];
	        this.desc = source["desc"];
	        this.streams = this.convertValues(source["streams"], StreamInfo);
	        this.streamId = source["streamId"];
	        this.content = this.convertValues(source["content"], Content);
	        this.folder = source["folder"];
	        this.phase = source["phase"];
	        this.percent = source["percent"];
	        this.downloaded = source["downloaded"];
	        this.total = source["total"];
	        this.speed = source["speed"];
	        this.eta = source["eta"];
	        this.message = source["message"];
	        this.filePath = source["filePath"];
	        this.error = source["error"];
	        this.createdAt = source["createdAt"];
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
	export class LoginResult {
	    state: string;
	    account?: bilibili.Account;
	
	    static createFrom(source: any = {}) {
	        return new LoginResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.account = this.convertValues(source["account"], bilibili.Account);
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
	export class PickTarget {
	    source: string;
	    mid: number;
	    folderId: number;
	    folders: Folder[];
	    videos: bilibili.VideoBrief[];
	    total: number;
	    needLogin: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PickTarget(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.mid = source["mid"];
	        this.folderId = source["folderId"];
	        this.folders = this.convertValues(source["folders"], Folder);
	        this.videos = this.convertValues(source["videos"], bilibili.VideoBrief);
	        this.total = source["total"];
	        this.needLogin = source["needLogin"];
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
	export class Preferences {
	    outputDir: string;
	    threads: number;
	    retryTimes: number;
	    nameTemplate: string;
	    quality: string;
	    audio: string;
	    codec: string;
	    content: Content;
	    proxy: string;
	    cookie: string;
	    account: bilibili.Account;
	
	    static createFrom(source: any = {}) {
	        return new Preferences(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.outputDir = source["outputDir"];
	        this.threads = source["threads"];
	        this.retryTimes = source["retryTimes"];
	        this.nameTemplate = source["nameTemplate"];
	        this.quality = source["quality"];
	        this.audio = source["audio"];
	        this.codec = source["codec"];
	        this.content = this.convertValues(source["content"], Content);
	        this.proxy = source["proxy"];
	        this.cookie = source["cookie"];
	        this.account = this.convertValues(source["account"], bilibili.Account);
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
	
	export class ToolResult {
	    outputPath: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new ToolResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.outputPath = source["outputPath"];
	        this.message = source["message"];
	    }
	}

}

