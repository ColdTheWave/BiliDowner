(function () {
    "use strict";

    /* ---------- 平台 ---------- */

    // macOS 的标题栏是隐藏的，要自己留出左上角红绿灯的位置；
    // Windows / Linux 用的是系统原生标题栏，不用再留。
    // 把平台挂到 <html> 上，交给 CSS 决定顶部怎么留白。
    var ua = navigator.userAgent;
    document.documentElement.dataset.os =
        /Windows/i.test(ua) ? "windows" : (/Linux/i.test(ua) ? "linux" : "darwin");

    /* ---------- 元素引用 ---------- */

    var ui = {
        rail: document.querySelectorAll(".rail-btn[data-page]"),
        themeBtn: document.getElementById("themeBtn"),
        railBadge: document.getElementById("railBadge"),

        urlInput: document.getElementById("urlInput"),
        resolveBtn: document.getElementById("resolveBtn"),
        parseHint: document.getElementById("parseHint"),

        pick: document.getElementById("pick"),
        pickSummary: document.getElementById("pickSummary"),
        pickAll: document.getElementById("pickAll"),
        pickToggle: document.getElementById("pickToggle"),
        pickFoot: document.getElementById("pickFoot"),
        pickFolders: document.getElementById("pickFolders"),
        pickList: document.getElementById("pickList"),
        pickAdd: document.getElementById("pickAdd"),
        urlClear: document.getElementById("urlClear"),

        tabs: document.querySelectorAll(".tab"),
        countPending: document.getElementById("countPending"),
        countActive: document.getElementById("countActive"),
        countDone: document.getElementById("countDone"),
        toolbarSets: document.querySelectorAll(".toolbar-set"),
        dirBtn: document.getElementById("dirBtn"),
        dirLabel: document.getElementById("dirLabel"),
        contentBtn: document.getElementById("contentBtn"),
        downloadAllBtn: document.getElementById("downloadAllBtn"),
        clearPendingBtn: document.getElementById("clearPendingBtn"),
        clearDoneBtn: document.getElementById("clearDoneBtn"),
        contentDialog: document.getElementById("contentDialog"),
        contentList: document.getElementById("contentList"),
        contentHint: document.getElementById("contentHint"),
        contentCancelBtn: document.getElementById("contentCancelBtn"),
        contentOkBtn: document.getElementById("contentOkBtn"),
        list: document.getElementById("list"),
        empty: document.getElementById("empty"),

        setDir: document.getElementById("setDir"),
        setDirBtn: document.getElementById("setDirBtn"),
        setQuality: document.getElementById("setQuality"),
        setAudio: document.getElementById("setAudio"),
        setCodec: document.getElementById("setCodec"),
        setNameTemplate: document.getElementById("setNameTemplate"),
        nameVars: document.getElementById("nameVars"),
        namePreview: document.getElementById("namePreview"),
        setThreads: document.getElementById("setThreads"),
        setRetry: document.getElementById("setRetry"),
        setProxy: document.getElementById("setProxy"),
        accountRow: document.getElementById("accountRow"),
        setFfmpeg: document.getElementById("setFfmpeg"),
        saveBtn: document.getElementById("saveBtn"),
        saveHint: document.getElementById("saveHint"),

        loginDialog: document.getElementById("loginDialog"),
        loginQR: document.getElementById("loginQR"),
        loginStatus: document.getElementById("loginStatus"),
        loginRefreshBtn: document.getElementById("loginRefreshBtn"),
        loginCloseBtn: document.getElementById("loginCloseBtn"),

        toolIDInput: document.getElementById("toolIDInput"),
        toolIDBtn: document.getElementById("toolIDBtn"),
        toolIDHint: document.getElementById("toolIDHint"),
        toolFilePath: document.getElementById("toolFilePath"),
        toolFileBtn: document.getElementById("toolFileBtn"),
        toolAudioBtn: document.getElementById("toolAudioBtn"),
        toolAudioFormat: document.getElementById("toolAudioFormat"),
        toolVideoBtn: document.getElementById("toolVideoBtn"),
        toolFileHint: document.getElementById("toolFileHint"),
        toolMergeVideo: document.getElementById("toolMergeVideo"),
        toolMergeVideoBtn: document.getElementById("toolMergeVideoBtn"),
        toolMergeAudio: document.getElementById("toolMergeAudio"),
        toolMergeAudioBtn: document.getElementById("toolMergeAudioBtn"),
        toolMergeBtn: document.getElementById("toolMergeBtn"),
        toolMergeHint: document.getElementById("toolMergeHint")
    };

    // Wails 按 Go 包名生成命名空间：service.Service -> go.service.Service
    function api() {
        return window.go && window.go.service && window.go.service.Service;
    }

    var EVENT_ITEM = "item:update";
    var THEME_KEY = "bilidowner:theme";

    var SUN_ICON = '<svg viewBox="0 0 20 20" width="20" height="20" aria-hidden="true">' +
        '<g fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round">' +
        '<circle cx="10" cy="10" r="4"/>' +
        '<path d="M10 2.2v2M10 15.8v2M2.2 10h2M15.8 10h2M4.5 4.5l1.4 1.4M14.1 14.1l1.4 1.4M15.5 4.5l-1.4 1.4M5.9 14.1l-1.4 1.4"/>' +
        "</g></svg>";
    var MOON_ICON = '<svg viewBox="0 0 20 20" width="20" height="20" aria-hidden="true">' +
        '<path d="M16 12.3A7 7 0 0 1 7.7 4a7 7 0 1 0 8.3 8.3z" fill="none" stroke="currentColor" ' +
        'stroke-width="1.7" stroke-linejoin="round"/></svg>';

    /* ---------- 状态 ---------- */

    // defaultContent 是「下载内容」的默认勾选，要和后端的 DefaultContent 保持一致
    function defaultContent() {
        return { cover: true, videoSound: true };
    }

    var state = {
        items: {},
        order: [],
        cards: {},
        tab: "pending",
        // pick 是解析结果勾选面板的临时状态
        pick: null,
        formOptions: null,
        content: defaultContent(),
        // quality 是已保存的画质档位。卡片上要给「还没解析出清晰度」的条目
        // 显示它，所以单独记一份，不能直接读设置页的控件（那个可能还没保存）
        quality: "0"
    };

    /* ---------- 通用工具 ---------- */

    function formatBytes(bytes) {
        if (!bytes || bytes <= 0) return "";
        if (bytes < 1024) return bytes + " B";
        if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + " KB";
        if (bytes < 1024 * 1024 * 1024) return (bytes / 1024 / 1024).toFixed(1) + " MB";
        return (bytes / 1024 / 1024 / 1024).toFixed(2) + " GB";
    }

    function formatDuration(seconds) {
        if (!seconds || seconds <= 0) return "";
        var total = Math.floor(seconds);
        var h = Math.floor(total / 3600);
        var m = Math.floor((total % 3600) / 60);
        var s = total % 60;
        if (h > 0) return h + " 小时 " + m + " 分";
        if (m > 0) return m + " 分 " + s + " 秒";
        return s + " 秒";
    }

    // formatDate 把 Unix 秒转成 2026-10-01 这样的日期。
    function formatDate(unixSeconds) {
        if (!unixSeconds || unixSeconds <= 0) return "";
        var date = new Date(unixSeconds * 1000);
        var pad = function (value) {
            return value < 10 ? "0" + value : String(value);
        };
        return date.getFullYear() + "-" + pad(date.getMonth() + 1) + "-" + pad(date.getDate());
    }

    function describeError(err) {
        if (!err) return "未知错误";
        if (typeof err === "string") return err;
        return err.message || String(err);
    }

    // Wails 的 macOS 端没有实现 JS 的 alert/confirm，统一走系统原生对话框
    function reportError(err) {
        api().Notify("操作失败", describeError(err));
    }

    function notify(message) {
        api().Notify("提示", message);
    }

    function actionButton(label, handler, className) {
        var button = document.createElement("button");
        button.className = className || "btn ghost sm";
        button.type = "button";
        button.textContent = label;
        button.addEventListener("click", handler);
        return button;
    }

    /* ---------- 页面与主题 ---------- */

    function switchPage(page) {
        document.querySelectorAll(".page").forEach(function (section) {
            section.classList.toggle("is-active", section.dataset.page === page);
        });
        ui.rail.forEach(function (button) {
            button.classList.toggle("is-active", button.dataset.page === page);
        });
    }

    function switchTab(tab) {
        state.tab = tab;
        ui.tabs.forEach(function (button) {
            button.classList.toggle("is-active", button.dataset.tab === tab);
        });
        applyToolbar();
        renderList();
    }

    // applyToolbar 每个标签页有自己独立的一组按钮：待下载是操作行，下载中不放按钮，
    // 已下载只有「清空记录」。工具栏本身始终保留高度，这样各页的空状态停在同一高度。
    function applyToolbar() {
        ui.toolbarSets.forEach(function (set) {
            set.classList.toggle("hidden", set.dataset.tab !== state.tab);
        });
    }

    function applyTheme(theme) {
        document.documentElement.dataset.theme = theme;
        localStorage.setItem(THEME_KEY, theme);
        ui.themeBtn.innerHTML = theme === "dark" ? SUN_ICON : MOON_ICON;
        ui.themeBtn.title = theme === "dark" ? "切换到浅色" : "切换到暗色";
    }

    function toggleTheme() {
        applyTheme(document.documentElement.dataset.theme === "dark" ? "light" : "dark");
    }

    /* ---------- 列表 ---------- */

    function tabsOf(item) {
        // 待下载里同时容纳解析失败和被取消的条目：
        // 顶部「下载视频」会把它们一起重下，不需要卡片上再放单独的下载按钮。
        if (item.state === "done") return "done";
        if (item.state === "downloading") return "active";
        return "pending";
    }

    function renderList() {
        var ids = state.order.filter(function (id) {
            var item = state.items[id];
            return item && tabsOf(item) === state.tab;
        });

        ui.list.innerHTML = "";
        Object.keys(state.cards).forEach(function (id) {
            if (ids.indexOf(id) < 0) {
                delete state.cards[id];
            }
        });

        ids.forEach(function (id) {
            var item = state.items[id];
            var card = state.cards[id];
            if (!card) {
                card = createCard(item);
                state.cards[id] = card;
            }
            ui.list.appendChild(card.root);
            renderCard(card, item);
        });

        ui.empty.classList.toggle("hidden", ids.length > 0);
        if (ids.length === 0) {
            ui.empty.textContent = state.tab === "done" ? "还没有下载记录" : "这里还什么都没有";
        }
        refreshCounts();
    }

    function refreshCounts() {
        var counts = { pending: 0, active: 0, done: 0 };
        state.order.forEach(function (id) {
            var item = state.items[id];
            if (item) counts[tabsOf(item)]++;
        });
        ui.countPending.textContent = counts.pending ? "(" + counts.pending + ")" : "";
        ui.countActive.textContent = counts.active ? "(" + counts.active + ")" : "";
        ui.countDone.textContent = counts.done ? "(" + counts.done + ")" : "";

        // 图标栏上的小红点提示正在下载的数量
        var running = state.order.filter(function (id) {
            var item = state.items[id];
            return item && item.state === "downloading";
        }).length;
        ui.railBadge.textContent = running > 0 ? String(running) : "";
        ui.railBadge.classList.toggle("hidden", running === 0);
    }

    function upsertItem(item, skipRender) {
        if (!item || !item.id) return;
        state.items[item.id] = item;
        if (state.order.indexOf(item.id) < 0) {
            state.order.push(item.id);
        }
        if (!skipRender) {
            renderList();
        }
    }

    /* ---------- 卡片 ---------- */

    function createCard(item) {
        var root = document.createElement("div");
        root.className = "card";

        var thumb = document.createElement("img");
        thumb.className = "card-thumb";
        thumb.alt = "";
        thumb.referrerPolicy = "no-referrer";
        // 列表可能几百条，封面按需加载，不要把整批图一次性全拉下来
        thumb.loading = "lazy";

        var main = document.createElement("div");
        main.className = "card-main";

        var title = document.createElement("p");
        title.className = "card-title";

        var facts = document.createElement("p");
        facts.className = "card-facts";

        var desc = document.createElement("p");
        desc.className = "card-desc";

        var bar = document.createElement("div");
        bar.className = "card-bar";
        var fill = document.createElement("span");
        bar.appendChild(fill);

        var foot = document.createElement("div");
        foot.className = "card-foot";
        var qualityLabel = document.createElement("span");
        qualityLabel.className = "label";
        qualityLabel.textContent = "画质";
        var select = document.createElement("select");
        var audioLabel = document.createElement("span");
        audioLabel.className = "card-audio hidden";
        var grow = document.createElement("span");
        grow.className = "grow";
        var status = document.createElement("span");
        status.className = "label";
        var reveal = document.createElement("button");
        reveal.className = "icon-btn";
        reveal.type = "button";
        reveal.title = "打开所在文件夹";
        reveal.innerHTML = '<svg viewBox="0 0 20 20" width="15" height="15" aria-hidden="true">' +
            '<g fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round">' +
            '<path d="M2.5 6.5h5l1.5 1.8h8.5v7.2h-15z"/><path d="M2.5 6.5V4.8h4l1.2 1.7"/>' +
            "</g></svg>";
        foot.appendChild(qualityLabel);
        foot.appendChild(select);
        foot.appendChild(audioLabel);
        foot.appendChild(status);
        foot.appendChild(grow);
        foot.appendChild(reveal);

        var error = document.createElement("p");
        error.className = "card-error hidden";

        var close = document.createElement("button");
        close.className = "card-close";
        close.type = "button";
        close.textContent = "✕";

        main.appendChild(title);
        main.appendChild(facts);
        main.appendChild(desc);
        main.appendChild(bar);
        main.appendChild(foot);
        main.appendChild(error);
        root.appendChild(thumb);
        root.appendChild(main);
        root.appendChild(close);

        var card = {
            root: root,
            thumb: thumb,
            coverUrl: null,
            item: item,
            title: title,
            facts: facts,
            desc: desc,
            bar: bar,
            fill: fill,
            qualityLabel: qualityLabel,
            select: select,
            audioLabel: audioLabel,
            status: status,
            reveal: reveal,
            error: error,
            state: "",
            optionCount: 0
        };

        select.addEventListener("change", function () {
            // 先就地刷新音质标签，不用等后端把新状态推回来
            card.item.streamId = select.value;
            applyAudioLabel(card, card.item);
            api().SetItemStream(card.item.id, select.value).catch(function (err) {
                reportError(err);
            });
        });

        reveal.addEventListener("click", function () {
            api().RevealInFinder(card.item.filePath).catch(function (err) {
                reportError(err);
            });
        });

        close.addEventListener("click", function () {
            // 后端会在删除时顺带取消正在进行的下载，这里不用区分状态
            api().RemoveItem(card.item.id).then(function () {
                delete state.items[card.item.id];
                state.order = state.order.filter(function (id) {
                    return id !== card.item.id;
                });
                renderList();
            }).catch(function (err) {
                reportError(err);
            });
        });

        return card;
    }

    // qualityLabelOf 把画质档位的值翻成显示名，找不到就返回空串
    function qualityLabelOf(value) {
        var options = (state.formOptions && state.formOptions.qualities) || [];
        for (var i = 0; i < options.length; i++) {
            if (options[i].value === value) {
                return options[i].label;
            }
        }
        return "";
    }

    // applyAudioLabel 按当前选中的清晰度显示对应的音质标签
    function applyAudioLabel(card, item) {
        var audio = "";
        (item.streams || []).forEach(function (stream) {
            if (stream.id === item.streamId) {
                audio = stream.audio || "";
            }
        });
        card.audioLabel.textContent = audio;
        card.audioLabel.classList.toggle("hidden", !audio);
    }

    function renderCard(card, item) {
        card.item = item;

        if (card.coverUrl !== item.cover) {
            card.coverUrl = item.cover;
            if (item.cover) {
                card.thumb.src = item.cover;
            } else {
                card.thumb.removeAttribute("src");
            }
        }

        if (card.title.textContent !== item.title) {
            card.title.textContent = item.title;
            card.title.title = item.title;
        }

        var pending = item.state === "pending";
        var downloading = item.state === "downloading";
        var done = item.state === "done";

        // 信息行：待下载显示 UP 主与时长，已下载显示完成日期与体积
        var facts = [];
        if (done) {
            if (item.owner) facts.push("UP 主：" + item.owner);
            if (item.downloaded > 0) facts.push("体积：" + formatBytes(item.downloaded));
        } else {
            if (item.owner) facts.push("UP 主：" + item.owner);
            if (item.duration > 0) facts.push("时长：" + formatDuration(item.duration));
            if (item.pubDate > 0) facts.push("发布：" + formatDate(item.pubDate));
        }
        var factsText = facts.join("　");
        if (card.facts.textContent !== factsText) {
            card.facts.textContent = factsText;
        }
        card.facts.classList.toggle("hidden", !factsText);

        // 简介只在待下载时显示，这里顺带折叠掉换行
        var descText = (item.desc || "").replace(/\s+/g, " ").trim();
        card.desc.textContent = descText;
        card.desc.title = descText;
        card.desc.classList.toggle("hidden", !descText || !pending);

        // 画质：已经解析出清晰度的条目给下拉自己挑；还没解析的（合集、UP 主批量加入）
        // 给不出档位，就把设置里选的那一档显示出来——下载时用的正是它。
        var hasStreams = pending && item.streams && item.streams.length > 0;
        card.select.classList.toggle("hidden", !hasStreams);
        card.qualityLabel.classList.toggle("hidden", !pending);
        if (pending && !hasStreams) {
            var configured = qualityLabelOf(state.quality);
            card.qualityLabel.textContent = configured
                ? "画质：" + configured + "（跟随设置）"
                : "画质：跟随设置";
        } else {
            card.qualityLabel.textContent = "画质";
        }
        if (hasStreams) {
            if (card.optionCount !== item.streams.length) {
                card.select.innerHTML = "";
                item.streams.forEach(function (stream) {
                    var option = document.createElement("option");
                    option.value = stream.id;
                    option.textContent = stream.quality + "　" + formatBytes(stream.size);
                    card.select.appendChild(option);
                });
                card.optionCount = item.streams.length;
            }
            if (card.select.value !== item.streamId) {
                card.select.value = item.streamId;
            }
        }
        applyAudioLabel(card, item);

        // 进度条只在下载中出现
        card.bar.classList.toggle("hidden", !downloading);
        if (downloading) {
            card.fill.style.width = Math.max(0, Math.min(100, item.percent || 0)) + "%";

            var parts = [];
            if (item.message) parts.push(item.message);
            if (item.percent > 0) parts.push(item.percent.toFixed(1) + "%");
            if (item.downloaded > 0) parts.push(formatBytes(item.downloaded));
            if (item.speed > 0) parts.push(formatBytes(item.speed) + "/s");
            card.status.textContent = parts.join("　");
        } else if (done) {
            card.status.textContent = item.downloaded > 0 ? formatBytes(item.downloaded) : "已完成";
        } else if (item.state === "failed") {
            card.status.textContent = "";
        } else if (item.state === "canceled") {
            card.status.textContent = "已取消";
        } else {
            card.status.textContent = "";
        }
        card.status.classList.toggle("hidden", !card.status.textContent);

        // 「打开所在文件夹」只在已下载且路径存在时出现
        card.reveal.classList.toggle("hidden", !done || !item.filePath);

        // 标记运行中的卡片，× 按钮在下载中同样可点，点下去会先取消再删除
        card.root.classList.toggle("is-running", downloading);

        var message = "";
        if (item.state === "failed" && item.error) {
            message = item.error;
        }
        card.error.textContent = message;
        card.error.classList.toggle("hidden", !message);

        card.state = item.state + ":" + item.phase;
    }

    /* ---------- 解析 ---------- */

    function setParseHint(text, kind) {
        ui.parseHint.textContent = text || "";
        ui.parseHint.className = "hint" + (kind ? " is-" + kind : "");
    }

    function resolve() {
        var url = ui.urlInput.value.trim();
        if (!url) {
            setParseHint("请先输入链接", "error");
            return;
        }

        // UP 主空间、合集、系列、收藏夹走另一条路：先列出视频让人勾选
        if (url.indexOf("space.bilibili.com/") >= 0) {
            resolveSpace(url);
            return;
        }

        ui.resolveBtn.disabled = true;
        setParseHint("正在解析…");

        api().Enqueue(url).then(function (items) {
            var list = items || [];
            openPick(url, list.map(function (item) {
                return {
                    bvid: item.bvid,
                    aid: item.aid,
                    title: item.title,
                    cover: item.cover,
                    coverRaw: item.coverRaw,
                    duration: item.duration,
                    // 单条解析结果已经带好了完整信息，直接复用，避免再解析一次
                    item: item
                };
            }), "已解析出 " + list.length + " 项，勾选后点「添加」");
        }).catch(function (err) {
            setParseHint("解析失败：" + describeError(err), "error");
        }).finally(function () {
            ui.resolveBtn.disabled = false;
        });
    }

    function resolveSpace(rawURL) {
        ui.resolveBtn.disabled = true;
        setParseHint("正在获取视频列表…");

        api().ResolveSpace(rawURL).then(function (target) {
            var videos = (target.videos || []).map(function (video) {
                return {
                    bvid: video.bvid,
                    title: video.title,
                    cover: video.cover,
                    coverRaw: video.coverRaw,
                    duration: video.duration
                };
            });
            openPick(rawURL, videos, "已获取视频列表，勾选后点「添加」", target);
        }).catch(function (err) {
            setParseHint(describeError(err), "error");
        }).finally(function () {
            ui.resolveBtn.disabled = false;
        });
    }

    // openPick 展开勾选面板。entries 里带 item 的表示已经解析完成，可以直接添加。
    function openPick(rawURL, entries, hint, target) {
        if (entries.length === 0 && !target) {
            setParseHint("这个链接下没有取到任何内容", "error");
            return;
        }

        // 默认只勾输入链接指向的那一条：合集、多 P 展开后动辄几十上百条，
        // 全勾容易误加一堆，一条不勾又得自己翻半天找刚才那个视频。
        var selected = {};
        var focusIndex = indexOfInputVideo(entries, rawURL);
        if (focusIndex >= 0) {
            selected[focusIndex] = true;
        }

        state.pick = {
            url: rawURL,
            entries: entries,
            // 用下标做键：分 P、课程章节这些条目的 bvid 会重复，拿 bvid 当键会串
            selected: selected,
            target: target || null
        };

        ui.pick.classList.remove("hidden");
        // 新解析出来的列表默认是展开的
        ui.pickList.classList.remove("hidden");
        ui.pickFoot.classList.remove("hidden");
        ui.pickToggle.classList.remove("is-collapsed");
        renderPick();
        scrollToPick(focusIndex);
        setParseHint(hint, "success");
    }

    // entryURL 取出一条结果对应的链接。已经解析过的条目挂在 item 里。
    function entryURL(entry) {
        return entry.url || (entry.item && entry.item.url) || "";
    }

    // videoKey 从链接里拆出 BV 号、av 号和分 P 页码。
    // 分 P 视频每一 P 共用一个 BV 号，只比编号会全部落到第一 P。
    function videoKey(rawURL) {
        var url = String(rawURL || "");
        var bv = url.match(/BV[0-9A-Za-z]{10}/);
        var av = url.match(/\/av(\d+)/i);
        return {
            bv: bv ? bv[0] : "",
            av: av ? av[1] : "",
            page: (url.match(/[?&]p=(\d+)/) || [])[1] || ""
        };
    }

    // sameVideo 判断一条结果是不是 key 指的那个视频。
    // BV 和 av 是同一个视频的两种编号，用户输入哪种都要能对上。
    function sameVideo(entry, key) {
        if (key.bv) {
            return entry.bvid === key.bv || videoKey(entryURL(entry)).bv === key.bv;
        }
        if (key.av) {
            return String(entry.aid || "") === key.av || videoKey(entryURL(entry)).av === key.av;
        }
        return false;
    }

    // indexOfInputVideo 找出列表里哪一条就是输入框里那个视频。
    // 找不到时返回 -1（例如从 UP 主空间、收藏夹解析出来的列表）。
    function indexOfInputVideo(entries, rawURL) {
        var key = videoKey(rawURL);
        if (!key.bv && !key.av) return -1;

        // 先严格比「编号 + 页码」
        for (var i = 0; i < entries.length; i++) {
            if (sameVideo(entries[i], key) && videoKey(entryURL(entries[i])).page === key.page) {
                return i;
            }
        }
        // 链接里没写 ?p= 时按编号找第一条（就是第一 P）
        for (var j = 0; j < entries.length; j++) {
            if (sameVideo(entries[j], key)) {
                return j;
            }
        }
        // 只剩一条时它必然就是输入的那个视频
        return entries.length === 1 ? 0 : -1;
    }

    // scrollToPick 把列表滚到默认选中的那一条，让它在可视区中间。
    function scrollToPick(index) {
        if (index < 0) return;
        var row = ui.pickList.querySelectorAll(".pick-item")[index];
        if (row) {
            row.scrollIntoView({ block: "center" });
        }
    }

    function closePick() {
        state.pick = null;
        ui.pick.classList.add("hidden");
        ui.pickList.innerHTML = "";
        ui.pickFolders.innerHTML = "";
    }

    function selectedCount() {
        var pick = state.pick;
        if (!pick) return 0;
        return Object.keys(pick.selected).length;
    }

    function pickSummaryText() {
        var pick = state.pick;
        if (!pick) return "";

        var parts = [];
        var target = pick.target;
        if (target) {
            if (target.needLogin) {
                parts.push("未登录，只能浏览合集与系列");
            } else if (target.source === "favorite") {
                parts.push("收藏夹共 " + target.total + " 个视频");
            } else if (target.folderId) {
                parts.push("分组内共 " + target.total + " 个视频");
            } else if (target.total > 0) {
                parts.push("共 " + target.total + " 个投稿");
            }
            // 翻页中途被风控或超时打断时，实际条数会少于总数，如实标出来
            if (pick.entries.length > 0 && target.total > pick.entries.length) {
                parts.push("已加载 " + pick.entries.length + " 个");
            }
        }
        parts.push("已选择 [ " + selectedCount() + " / " + pick.entries.length + " ]");
        return parts.join("　·　");
    }

    function renderPick() {
        var pick = state.pick;
        if (!pick) return;

        ui.pickSummary.textContent = pickSummaryText();
        renderFolderTabs(pick.target);

        var total = pick.entries.length;
        ui.pickAll.checked = total > 0 && selectedCount() === total;
        ui.pickAdd.textContent = selectedCount() > 0 ? "添加（" + selectedCount() + "）" : "添加";
        ui.pickAdd.disabled = selectedCount() === 0;

        ui.pickList.innerHTML = "";
        if (total === 0) {
            var empty = document.createElement("p");
            empty.className = "pick-empty";
            empty.textContent = (pick.target && (pick.target.folders || []).length > 0)
                ? "请先在上方选择一个分组"
                : "没有可选的视频";
            ui.pickList.appendChild(empty);
            return;
        }
        pick.entries.forEach(function (entry, index) {
            ui.pickList.appendChild(createPickItem(entry, index));
        });
    }

    function createPickItem(entry, index) {
        var row = document.createElement("label");
        row.className = "pick-item" + (state.pick.selected[index] ? " is-on" : "");

        var checkbox = document.createElement("input");
        checkbox.type = "checkbox";
        checkbox.name = "pick-item";
        checkbox.checked = !!state.pick.selected[index];
        checkbox.addEventListener("change", function () {
            if (checkbox.checked) {
                state.pick.selected[index] = true;
            } else {
                delete state.pick.selected[index];
            }
            row.classList.toggle("is-on", checkbox.checked);
            // 只刷新计数，不整块重渲染，免得列表滚动位置被重置
            ui.pickSummary.textContent = pickSummaryText();
            var total = state.pick.entries.length;
            ui.pickAll.checked = selectedCount() === total;
            ui.pickAdd.textContent = selectedCount() > 0 ? "添加（" + selectedCount() + "）" : "添加";
            ui.pickAdd.disabled = selectedCount() === 0;
        });

        var title = document.createElement("span");
        title.className = "pick-title";
        title.textContent = pickItemLabel(entry, index);
        title.title = pickItemLabel(entry, index);

        row.appendChild(checkbox);
        row.appendChild(title);
        return row;
    }

    // pickItemLabel 是列表里一行的文字。
    // 展开成多条时前面带上序号，和参考图一致；只有一条时不加这个多余的前缀。
    function pickItemLabel(entry, index) {
        if (state.pick.entries.length <= 1) {
            return entry.title;
        }
        return "第 " + (index + 1) + " 集｜" + entry.title;
    }

    // togglePickList 收起 / 展开解析结果列表
    function togglePickList() {
        var collapsed = ui.pickList.classList.toggle("hidden");
        ui.pickFoot.classList.toggle("hidden", collapsed);
        ui.pickToggle.classList.toggle("is-collapsed", collapsed);
        ui.pickToggle.title = collapsed ? "展开列表" : "收起列表";
    }

    // syncUrlClear 输入框为空时把清空按钮藏起来
    function syncUrlClear() {
        ui.urlClear.classList.toggle("hidden", ui.urlInput.value.trim() === "");
    }

    function renderFolderTabs(target) {
        ui.pickFolders.innerHTML = "";
        var folders = (target && target.folders) || [];
        if (folders.length === 0) {
            ui.pickFolders.classList.add("hidden");
            return;
        }
        ui.pickFolders.classList.remove("hidden");

        folders.forEach(function (folder) {
            var button = document.createElement("button");
            button.className = "folder-tab" + (folder.id === target.folderId ? " is-on" : "");
            button.type = "button";
            button.textContent = folder.name + "（" + folder.total + "）";
            button.addEventListener("click", function () {
                loadFolder(target, folder);
            });
            ui.pickFolders.appendChild(button);
        });
    }

    // loadFolder 切换到合集 / 系列 / 收藏夹里的另一个分组
    function loadFolder(target, folder) {
        ui.pickSummary.textContent = "正在获取内容…";
        ui.pickList.innerHTML = "";

        var url = "https://space.bilibili.com/" + target.mid;
        if (folder.kind === "series") {
            url += "/channel/seriesdetail?sid=" + folder.id;
        } else if (folder.kind === "favorite") {
            url += "/favlist?fid=" + folder.id;
        } else {
            url += "/channel/collectiondetail?sid=" + folder.id;
        }

        api().ResolveSpace(url).then(function (next) {
            var entries = (next.videos || []).map(function (video) {
                return {
                    bvid: video.bvid,
                    title: video.title,
                    cover: video.cover,
                    coverRaw: video.coverRaw,
                    duration: video.duration
                };
            });
            state.pick.target = next;
            state.pick.entries = entries;
            state.pick.selected = {};
            entries.forEach(function (entry, index) {
                state.pick.selected[index] = true;
            });
            renderPick();
        }).catch(function (err) {
            ui.pickSummary.textContent = describeError(err);
        });
    }

    function toggleAllPick() {
        var pick = state.pick;
        if (!pick) return;

        if (ui.pickAll.checked) {
            var selected = {};
            pick.entries.forEach(function (entry, index) {
                selected[index] = true;
            });
            pick.selected = selected;
        } else {
            pick.selected = {};
        }
        renderPick();
    }

    function confirmPick() {
        var pick = state.pick;
        if (!pick) return;

        var chosen = [];
        pick.entries.forEach(function (entry, index) {
            if (pick.selected[index]) chosen.push(entry);
        });
        if (chosen.length === 0) {
            notify("请先勾选要添加的视频");
            return;
        }

        ui.pickAdd.disabled = true;

        // 解析阶段后端把这些条目放在暂存区里，这里只确认勾中的那几条，
        // 没勾的后端会自动丢弃，不用再逐条删
        var stagedIds = chosen.filter(function (entry) {
            return entry.item;
        }).map(function (entry) {
            return entry.item.id;
        });

        // 只有基础信息的（UP 主空间、收藏夹那些）交给后端批量入队
        var briefs = chosen.filter(function (entry) {
            return !entry.item;
        }).map(function (entry) {
            return {
                bvid: entry.bvid,
                title: entry.title,
                cover: entry.cover,
                coverRaw: entry.coverRaw,
                duration: entry.duration
            };
        });

        api().ConfirmPick(stagedIds).then(function (items) {
            (items || []).forEach(function (item) {
                upsertItem(item, true);
            });
            if (briefs.length === 0) {
                return 0;
            }
            return api().EnqueueVideos(briefs).then(function (added) {
                (added || []).forEach(function (item) {
                    upsertItem(item, true);
                });
                return added ? added.length : 0;
            });
        }).then(function (count) {
            closePick();
            ui.urlInput.value = "";
            syncUrlClear();
            setParseHint("已把 " + (stagedIds.length + count) + " 个视频加入「待下载」", "success");
        }).catch(reportError).finally(function () {
            ui.pickAdd.disabled = false;
        });
    }

    /* ---------- 列表操作 ---------- */

    function downloadAll() {
        api().StartAll().then(function (count) {
            if (count === 0) {
                notify("没有可下载的条目");
                return;
            }
            switchTab("active");
        }).catch(reportError);
    }

    // reloadItems 重新拉一次完整列表，清空这类按范围生效的操作之后用它对齐本地状态
    function reloadItems() {
        api().ListItems().then(function (items) {
            state.items = {};
            state.order = [];
            state.cards = {};
            (items || []).forEach(function (item) {
                upsertItem(item, true);
            });
            renderList();
        }).catch(reportError);
    }

    // 待下载的清空只影响这一页，已下载的条目与历史记录都不动
    function clearPending() {
        api().Confirm("清空待下载", "将清空待下载列表，正在下载与已下载的条目都会保留。")
            .then(function (confirmed) {
                if (!confirmed) return;
                api().ClearPending().then(reloadItems).catch(reportError);
            })
            .catch(reportError);
    }

    // 清空记录会连历史库一起清掉，但磁盘上已经下好的文件不动
    function clearDone() {
        api().Confirm("清空记录", "将清空已下载列表与历史记录，磁盘上已下载的文件不会被删除。")
            .then(function (confirmed) {
                if (!confirmed) return;
                api().ClearDone().then(reloadItems).catch(reportError);
            })
            .catch(reportError);
    }

    function selectOutputDir() {
        api().SelectOutputDir().then(function (dir) {
            if (!dir) return;
            ui.setDir.value = dir;
            ui.dirLabel.textContent = dir;
        }).catch(reportError);
    }

    /* ---------- 设置 ---------- */

    function setSaveHint(text, kind) {
        ui.saveHint.textContent = text || "";
        ui.saveHint.className = "hint" + (kind ? " is-" + kind : "");
    }

    // renderRadios 渲染一组单选项
    function renderRadios(container, name, options, current, onChange) {
        container.innerHTML = "";
        options.forEach(function (option) {
            var label = document.createElement("label");
            label.className = option.value === current ? "is-on" : "";

            var input = document.createElement("input");
            input.type = "radio";
            input.name = name;
            input.value = option.value;
            input.checked = option.value === current;
            input.addEventListener("change", function () {
                container.querySelectorAll("label").forEach(function (node) {
                    node.classList.toggle("is-on", node.contains(input));
                });
                if (onChange) onChange(option.value);
            });

            var text = document.createElement("span");
            text.textContent = option.label;

            label.appendChild(input);
            label.appendChild(text);
            container.appendChild(label);
        });
    }

    function readRadio(container, fallback) {
        var checked = container.querySelector("input:checked");
        return checked ? checked.value : fallback;
    }

    /* ---------- 下载内容面板 ---------- */

    // 这两项是同一份画面的两种产出，只能选一个
    var VIDEO_KEYS = ["videoSilent", "videoSound"];

    // 打开面板时先备份，取消或按 Esc 关掉要还原，不能让勾选白白改动
    var contentBackup = null;
    var contentSaved = false;

    function openContentDialog() {
        contentBackup = JSON.parse(JSON.stringify(state.content));
        contentSaved = false;
        setContentHint("");
        renderContentOptions();
        ui.contentDialog.showModal();
    }

    // renderContentOptions 按候选项渲染竖排勾选列表
    function renderContentOptions() {
        var options = (state.formOptions && state.formOptions.contents) || [];
        var rows = [];
        ui.contentList.innerHTML = "";

        options.forEach(function (option) {
            var row = document.createElement("label");
            var input = document.createElement("input");
            input.type = "checkbox";
            input.value = option.value;
            input.checked = !!state.content[option.value];

            var text = document.createElement("span");
            text.textContent = option.label;

            var entry = { key: option.value, input: input, row: row };
            entry.sync = function () {
                entry.row.className = entry.input.checked ? "option-row is-on" : "option-row";
            };
            rows.push(entry);

            input.addEventListener("change", function () {
                state.content[entry.key] = entry.input.checked;
                if (entry.input.checked && VIDEO_KEYS.indexOf(entry.key) >= 0) {
                    rows.forEach(function (other) {
                        if (other.key !== entry.key && VIDEO_KEYS.indexOf(other.key) >= 0) {
                            state.content[other.key] = false;
                            other.input.checked = false;
                            other.sync();
                        }
                    });
                }
                entry.sync();
            });

            entry.sync();
            row.appendChild(input);
            row.appendChild(text);
            ui.contentList.appendChild(row);
        });
    }

    function setContentHint(text) {
        ui.contentHint.textContent = text || "";
        ui.contentHint.classList.toggle("hidden", !text);
    }

    function saveContent() {
        var prefs = collectPreferences();
        ui.contentOkBtn.disabled = true;
        api().SavePreferences(prefs).then(function () {
            contentSaved = true;
            rememberPreferences(prefs);
            // 面板改的是默认值，只对新加入的条目生效；
            // 待下载里已经躺着的条目也要一起改，否则改完再点下载会发现没起作用
            applyContentToItems();
            ui.contentDialog.close();
        }).catch(function (err) {
            setContentHint(describeError(err));
        }).finally(function () {
            ui.contentOkBtn.disabled = false;
        });
    }

    // applyContentToItems 把当前勾选同步给待下载里的每一条
    function applyContentToItems() {
        state.order.forEach(function (id) {
            var item = state.items[id];
            if (!item || tabsOf(item) !== "pending") return;
            api().SetItemContent(id, state.content).catch(reportError);
        });
    }

    /* ---------- 命名规则 ---------- */
    var NAME_VARS = [
        { label: "标题", value: "%title%" },
        { label: "UP 主", value: "%up%" },
        { label: "BV 号", value: "%bvid%" },
        { label: "画质", value: "%quality%" },
        { label: "编码", value: "%codec%" },
        { label: "音质", value: "%audio%" },
        { label: "发布日期", value: "%date%" },
        { label: "下载日期", value: "%today%" },
        { label: "序号", value: "%index%" },
        { label: "序号补零", value: "%index:3%" }
    ];

    function renderNameVars() {
        ui.nameVars.innerHTML = "";
        NAME_VARS.forEach(function (item) {
            var chip = document.createElement("button");
            chip.className = "chip";
            chip.type = "button";
            chip.textContent = item.label + " " + item.value;
            chip.title = "点击插入 " + item.value;
            chip.addEventListener("click", function () {
                insertAtCursor(ui.setNameTemplate, item.value);
                renderNamePreview();
            });
            ui.nameVars.appendChild(chip);
        });
    }

    function insertAtCursor(input, text) {
        var start = input.selectionStart == null ? input.value.length : input.selectionStart;
        var end = input.selectionEnd == null ? input.value.length : input.selectionEnd;
        input.value = input.value.slice(0, start) + text + input.value.slice(end);
        var caret = start + text.length;
        input.focus();
        input.setSelectionRange(caret, caret);
    }

    // renderNamePreview 用示例数据渲染一遍模板，让用户看到实际效果
    function renderNamePreview() {
        var template = ui.setNameTemplate.value || "%title%";
        var sample = {
            "%title%": "起风了",
            "%quality%": "高清 1080P",
            "%codec%": "AVC",
            "%audio%": "Hi-Res 无损",
            "%up%": "买辣椒也用券",
            "%bvid%": "BV1GJ411x7h7",
            "%date%": "2024-05-01",
            "%today%": formatDate(Math.floor(Date.now() / 1000))
        };
        var result = template.replace(/%[a-z]+(?::\d+)?%/gi, function (token) {
            var lower = token.toLowerCase();
            if (Object.prototype.hasOwnProperty.call(sample, lower)) {
                return sample[lower];
            }
            var index = /^%index(?::(\d+))?%$/i.exec(token);
            if (index) {
                var width = index[1] ? parseInt(index[1], 10) : 0;
                return width > 0 ? padNumber(7, width) : "7";
            }
            return token;
        });
        ui.namePreview.textContent = "预览：" + result;
    }

    function padNumber(value, width) {
        var text = String(value);
        while (text.length < width) text = "0" + text;
        return text;
    }

    function loadPreferences() {
        return api().GetPreferences().then(function (prefs) {
            ui.setDir.value = prefs.outputDir || "";
            ui.dirLabel.textContent = prefs.outputDir || "—";
            ui.setNameTemplate.value = prefs.nameTemplate || "%title%";
            ui.setProxy.value = prefs.proxy || "";
            state.content = prefs.content || defaultContent();
            state.quality = prefs.quality || "0";

            if (state.formOptions) {
                renderRadios(ui.setQuality, "quality", state.formOptions.qualities, prefs.quality || "0");
                renderRadios(ui.setAudio, "audio", state.formOptions.audios, prefs.audio || "0");
                renderRadios(ui.setCodec, "codec", state.formOptions.codecs, prefs.codec || "0");
            }
            renderRadios(ui.setThreads, "threads", threadOptions(), String(prefs.threads || 3));
            renderRadios(ui.setRetry, "retry", retryOptions(), String(prefs.retryTimes || 5));
            renderNamePreview();
        }).catch(function (err) {
            setSaveHint(describeError(err), "error");
        });
    }

    function threadOptions() {
        return [1, 2, 3, 4, 5, 6].map(function (value) {
            return { label: value + " 个", value: String(value) };
        });
    }

    function retryOptions() {
        return [1, 3, 5, 10, 20].map(function (value) {
            return { label: value + " 次", value: String(value) };
        });
    }

    // collectPreferences 汇总设置页各控件当前的值。
    // 后端保存时是整个配置整体替换，所以任何一处保存都要带上完整的一份。
    function collectPreferences() {
        return {
            outputDir: ui.setDir.value,
            threads: parseInt(readRadio(ui.setThreads, "3"), 10),
            retryTimes: parseInt(readRadio(ui.setRetry, "5"), 10),
            nameTemplate: ui.setNameTemplate.value.trim(),
            quality: readRadio(ui.setQuality, "0"),
            audio: readRadio(ui.setAudio, "0"),
            codec: readRadio(ui.setCodec, "0"),
            content: state.content,
            proxy: ui.setProxy.value.trim()
        };
    }

    // rememberPreferences 把刚保存的设置同步到本地状态。
    // 待下载卡片上「画质：xxx（跟随设置）」那行要跟着变，所以顺手重绘一次。
    function rememberPreferences(prefs) {
        state.quality = prefs.quality;
        renderList();
    }

    function savePreferences() {
        var prefs = collectPreferences();

        ui.saveBtn.disabled = true;
        api().SavePreferences(prefs).then(function () {
            ui.dirLabel.textContent = prefs.outputDir;
            rememberPreferences(prefs);
            setSaveHint("设置已保存", "success");
        }).catch(function (err) {
            setSaveHint(describeError(err), "error");
        }).finally(function () {
            ui.saveBtn.disabled = false;
        });
    }

    function checkFFmpeg() {
        api().CheckFFmpeg().then(function (status) {
            if (status && status.ok) {
                ui.setFfmpeg.textContent = status.version;
                ui.setFfmpeg.className = "status is-ok";
            } else {
                ui.setFfmpeg.textContent = (status && status.message) || "不可用，下载后无法合并音视频";
                ui.setFfmpeg.className = "status is-error";
            }
        }).catch(function (err) {
            ui.setFfmpeg.textContent = describeError(err);
            ui.setFfmpeg.className = "status is-error";
        });
    }

    /* ---------- 扫码登录 ---------- */

    var loginTimer = null;

    function setLoginStatus(text, isError) {
        ui.loginStatus.textContent = text || "";
        ui.loginStatus.className = "hint" + (isError ? " is-error" : "");
    }

    function stopLoginPolling() {
        if (loginTimer) {
            clearInterval(loginTimer);
            loginTimer = null;
        }
    }

    function renderAccount(account) {
        ui.accountRow.innerHTML = "";

        if (!account || !account.mid) {
            ui.accountRow.appendChild(actionButton("扫码登录", openLogin, "btn primary"));
            var tip = document.createElement("span");
            tip.className = "hint";
            tip.textContent = "未登录只能获取 360P / 480P";
            ui.accountRow.appendChild(tip);
            return;
        }

        var avatar = document.createElement("img");
        avatar.className = "avatar";
        avatar.alt = "";
        avatar.referrerPolicy = "no-referrer";
        avatar.src = account.face;
        ui.accountRow.appendChild(avatar);

        var name = document.createElement("span");
        name.className = "account-name";
        name.textContent = account.name;
        ui.accountRow.appendChild(name);

        if (account.isVip) {
            var vip = document.createElement("span");
            vip.className = "hint";
            vip.textContent = "大会员";
            ui.accountRow.appendChild(vip);
        }

        ui.accountRow.appendChild(actionButton("我的收藏夹", openFavorites, "btn ghost sm"));
        ui.accountRow.appendChild(actionButton("退出登录", logout, "btn ghost sm"));
    }

    function loadAccount() {
        return api().GetAccount().then(renderAccount).catch(function () {
            renderAccount(null);
        });
    }

    function openLogin() {
        ui.loginDialog.showModal();
        refreshQRCode();
    }

    function refreshQRCode() {
        stopLoginPolling();
        setLoginStatus("正在获取二维码…");
        ui.loginQR.classList.add("hidden");
        ui.loginRefreshBtn.classList.add("hidden");

        api().StartLogin().then(function (qr) {
            ui.loginQR.src = qr.image;
            ui.loginQR.classList.remove("hidden");
            setLoginStatus("请用哔哩哔哩手机客户端扫码");
            startLoginPolling(qr.key);
        }).catch(function (err) {
            setLoginStatus(describeError(err), true);
            ui.loginRefreshBtn.classList.remove("hidden");
        });
    }

    function startLoginPolling(key) {
        stopLoginPolling();
        loginTimer = setInterval(function () {
            api().PollLogin(key).then(function (result) {
                if (result.state === "waiting") {
                    setLoginStatus("等待扫码…");
                } else if (result.state === "scanned") {
                    setLoginStatus("已扫码，请在手机上确认");
                } else if (result.state === "expired") {
                    stopLoginPolling();
                    setLoginStatus("二维码已过期，请刷新", true);
                    ui.loginRefreshBtn.classList.remove("hidden");
                } else if (result.state === "success") {
                    stopLoginPolling();
                    ui.loginDialog.close();
                    renderAccount(result.account);
                    setSaveHint("登录成功，重新解析即可获取更高画质", "success");
                }
            }).catch(function (err) {
                stopLoginPolling();
                setLoginStatus(describeError(err), true);
                ui.loginRefreshBtn.classList.remove("hidden");
            });
        }, 1500);
    }

    function logout() {
        api().Logout().then(function () {
            renderAccount(null);
            setSaveHint("已退出登录", "success");
        }).catch(reportError);
    }

    function openFavorites() {
        setSaveHint("正在获取收藏夹…");
        api().ListFavorites().then(function (target) {
            setSaveHint("");
            var entries = (target.videos || []).map(function (video) {
                return {
                    bvid: video.bvid,
                    title: video.title,
                    cover: video.cover,
                    coverRaw: video.coverRaw,
                    duration: video.duration
                };
            });
            switchPage("parse");
            openPick("", entries, "已获取收藏夹内容，勾选后点「添加」", target);
        }).catch(function (err) {
            setSaveHint(describeError(err), "error");
        });
    }

    /* ---------- 工具箱 ---------- */

    var toolBusy = false;

    function setToolHint(element, text, kind) {
        element.textContent = text || "";
        element.className = "hint" + (kind ? " is-" + kind : "");
    }

    function setToolBusy(busy) {
        toolBusy = busy;
        ui.toolAudioBtn.disabled = busy;
        ui.toolAudioFormat.disabled = busy;
        ui.toolVideoBtn.disabled = busy;
        ui.toolMergeBtn.disabled = busy;
    }

    function convertID() {
        var input = ui.toolIDInput.value.trim();
        if (!input) {
            setToolHint(ui.toolIDHint, "请先输入 BV 号或 av 号", "error");
            return;
        }

        api().ConvertID(input).then(function (result) {
            ui.toolIDInput.value = result;
            setToolHint(ui.toolIDHint, "转换结果：" + result, "success");
        }).catch(function (err) {
            setToolHint(ui.toolIDHint, describeError(err), "error");
        });
    }

    function pickToolFile(kind, input) {
        api().SelectFile(kind).then(function (path) {
            if (!path) return;
            input.value = path;
        }).catch(reportError);
    }

    function runExtract(audio) {
        var path = ui.toolFilePath.value.trim();
        if (!path) {
            setToolHint(ui.toolFileHint, "请先选择一个视频文件", "error");
            return;
        }
        if (toolBusy) return;

        setToolBusy(true);
        setToolHint(ui.toolFileHint, audio ? "正在分离音频…" : "正在分离视频…");

        var task = audio
            ? api().ExtractAudio(path, ui.toolAudioFormat.value)
            : api().ExtractVideo(path);
        task.then(function (result) {
            setToolHint(ui.toolFileHint, result.message + "：" + result.outputPath, "success");
        }).catch(function (err) {
            setToolHint(ui.toolFileHint, describeError(err), "error");
        }).finally(function () {
            setToolBusy(false);
        });
    }

    function runMerge() {
        if (toolBusy) return;
        var videoPath = ui.toolMergeVideo.value.trim();
        var audioPath = ui.toolMergeAudio.value.trim();
        if (!videoPath || !audioPath) {
            setToolHint(ui.toolMergeHint, "请先分别选择视频文件和音频文件", "error");
            return;
        }

        setToolBusy(true);
        setToolHint(ui.toolMergeHint, "正在合并…");

        api().MergeMedia(videoPath, audioPath).then(function (result) {
            setToolHint(ui.toolMergeHint, result.message + "：" + result.outputPath, "success");
        }).catch(function (err) {
            setToolHint(ui.toolMergeHint, describeError(err), "error");
        }).finally(function () {
            setToolBusy(false);
        });
    }

    /* ---------- 事件绑定 ---------- */

    function bindEvents() {
        ui.rail.forEach(function (button) {
            button.addEventListener("click", function () {
                switchPage(button.dataset.page);
            });
        });
        ui.themeBtn.addEventListener("click", toggleTheme);

        ui.tabs.forEach(function (button) {
            button.addEventListener("click", function () {
                switchTab(button.dataset.tab);
            });
        });

        ui.resolveBtn.addEventListener("click", resolve);
        ui.urlInput.addEventListener("keydown", function (event) {
            if (event.key === "Enter") resolve();
        });

        ui.pickAll.addEventListener("change", toggleAllPick);
        ui.pickAdd.addEventListener("click", confirmPick);
        ui.pickToggle.addEventListener("click", togglePickList);

        ui.urlInput.addEventListener("input", syncUrlClear);
        ui.urlClear.addEventListener("click", function () {
            ui.urlInput.value = "";
            syncUrlClear();
            ui.urlInput.focus();
        });

        ui.dirBtn.addEventListener("click", selectOutputDir);
        ui.contentBtn.addEventListener("click", openContentDialog);
        ui.contentCancelBtn.addEventListener("click", function () {
            ui.contentDialog.close();
        });
        ui.contentOkBtn.addEventListener("click", saveContent);
        // 用右上角或 Esc 关掉时，把勾选还原成打开前的样子
        ui.contentDialog.addEventListener("close", function () {
            if (!contentSaved && contentBackup) {
                state.content = contentBackup;
            }
            contentBackup = null;
        });

        ui.downloadAllBtn.addEventListener("click", downloadAll);
        ui.clearPendingBtn.addEventListener("click", clearPending);
        ui.clearDoneBtn.addEventListener("click", clearDone);

        ui.setDirBtn.addEventListener("click", selectOutputDir);
        ui.saveBtn.addEventListener("click", savePreferences);
        ui.setNameTemplate.addEventListener("input", renderNamePreview);

        ui.loginRefreshBtn.addEventListener("click", refreshQRCode);
        ui.loginCloseBtn.addEventListener("click", function () {
            ui.loginDialog.close();
        });
        // 关掉弹窗就停止轮询，避免后台一直请求
        ui.loginDialog.addEventListener("close", stopLoginPolling);

        ui.toolIDBtn.addEventListener("click", convertID);
        ui.toolIDInput.addEventListener("keydown", function (event) {
            if (event.key === "Enter") convertID();
        });
        ui.toolFileBtn.addEventListener("click", function () {
            pickToolFile("video", ui.toolFilePath);
        });
        ui.toolAudioBtn.addEventListener("click", function () {
            runExtract(true);
        });
        ui.toolVideoBtn.addEventListener("click", function () {
            runExtract(false);
        });
        ui.toolMergeVideoBtn.addEventListener("click", function () {
            pickToolFile("video", ui.toolMergeVideo);
        });
        ui.toolMergeAudioBtn.addEventListener("click", function () {
            pickToolFile("audio", ui.toolMergeAudio);
        });
        ui.toolMergeBtn.addEventListener("click", runMerge);

        window.runtime.EventsOn(EVENT_ITEM, function (item) {
            upsertItem(item);
        });
    }

    /* ---------- 启动 ---------- */

    function boot() {
        applyTheme(document.documentElement.dataset.theme || "light");
        bindEvents();
        renderNameVars();
        switchPage("parse");
        applyToolbar();

        // 先拿到候选项和已保存的设置，再拉列表：
        // 卡片上「画质：xxx（跟随设置）」要用设置里的档位，顺序不能反
        api().GetFormOptions().then(function (options) {
            state.formOptions = options;
            return loadPreferences();
        }).catch(function () {
            return loadPreferences();
        }).then(function () {
            reloadItems();
        });

        checkFFmpeg();
        loadAccount();
    }

    if (document.readyState === "loading") {
        document.addEventListener("DOMContentLoaded", boot);
    } else {
        boot();
    }
})();
