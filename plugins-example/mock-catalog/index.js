var CATALOG = [
  {
    itemId: "washi-morning",
    title: "Washi Morning",
    artist: "Paper Atelier",
    album: "Quiet Rooms",
    durationMs: 184000,
    section: "featured",
    replayGainDb: -1.2
  },
  {
    itemId: "rain-on-engawa",
    title: "Rain on Engawa",
    artist: "Kiri Ensemble",
    album: "Quiet Rooms",
    durationMs: 212000,
    section: "featured",
    replayGainDb: 0
  },
  {
    itemId: "sumi-after-midnight",
    title: "Sumi After Midnight",
    artist: "Monochrome Trio",
    album: "Late Tea",
    durationMs: 246000,
    section: "night",
    replayGainDb: -0.8
  }
];

var COLLECTIONS = [
  {
    id: "quiet-rooms",
    kind: "album",
    title: "Quiet Rooms",
    subtitle: "Paper Atelier · Kiri Ensemble",
    description: "用于演示 MusicForEV 插件协议 v1 的离线示例专辑。",
    trackCount: 2
  }
];

var LYRICS = {
  "washi-morning": {
    lrc: "[ti:Washi Morning]\n[00:00.50]<00:00.50>Pale <00:01.20>light <00:01.90>across <00:02.60>warm paper<00:03.60>\n[00:04.20]Kettle hums in a quiet room\n",
    tlyric: "[00:00.50]微光轻落暖白和纸\n[00:04.20]茶壶在静室里低声轻鸣\n"
  },
  "rain-on-engawa": {
    lrc: "[00:01.00]Soft raindrops trace the cedar eaves\n[00:05.50]Evening settles slow and clear\n",
    tlyric: "[00:01.00]细雨顺着杉木屋檐滑落\n[00:05.50]暮色清朗而缓缓沉静\n"
  }
};

function browse(cursor, section) {
  var active = section || "featured";
  var tracks = [];
  for (var i = 0; i < CATALOG.length; i++) {
    if (active === "all" || CATALOG[i].section === active) {
      tracks.push(CATALOG[i]);
    }
  }
  return {
    section: active,
    sections: [
      { id: "featured", title: "编辑精选" },
      { id: "night", title: "深夜静听" },
      { id: "all", title: "全部示例" }
    ],
    title: active === "night" ? "深夜静听" : "示例推荐",
    tracks: tracks,
    collections: active === "featured" ? COLLECTIONS : [],
    hasMore: false
  };
}

function search(query, kind, page) {
  var q = String(query || "").toLowerCase().trim();
  if (!q) {
    return { tracks: [], collections: [], hasMore: false };
  }
  var tracks = [];
  var collections = [];
  if (!kind || kind === "track" || kind === "artist") {
    for (var i = 0; i < CATALOG.length; i++) {
      var t = CATALOG[i];
      if (
        t.title.toLowerCase().indexOf(q) >= 0 ||
        t.artist.toLowerCase().indexOf(q) >= 0 ||
        t.album.toLowerCase().indexOf(q) >= 0
      ) {
        tracks.push(t);
      }
    }
  }
  if (!kind || kind === "album" || kind === "playlist") {
    for (var j = 0; j < COLLECTIONS.length; j++) {
      var c = COLLECTIONS[j];
      if (c.title.toLowerCase().indexOf(q) >= 0 || c.subtitle.toLowerCase().indexOf(q) >= 0) {
        collections.push(c);
      }
    }
  }
  return { tracks: tracks, collections: collections, hasMore: false };
}

function getCollection(kind, id, page) {
  var tracks = [];
  for (var i = 0; i < CATALOG.length; i++) {
    if (CATALOG[i].album === "Quiet Rooms") {
      tracks.push(CATALOG[i]);
    }
  }
  return {
    collection: COLLECTIONS[0],
    tracks: tracks,
    hasMore: false
  };
}

function resolveStream(itemId, quality) {
  var cfg = host.settings.get() || {};
  var base = String(cfg.streamBaseUrl || "").replace(/\/+$/, "");
  if (!base) {
    throw new Error("请在 mock-catalog 插件设置中配置本地测试 streamBaseUrl 并授权本机地址");
  }
  var headers = {};
  var token = host.secrets.get("sessionToken");
  if (token) {
    headers["Authorization"] = "Bearer " + token;
  }
  return {
    streams: [
      {
        url: base + "/audio/" + encodeURIComponent(itemId) + ".m4a?token=demo-secret",
        headers: headers,
        format: "m4a",
        codec: "mp4a.40.5",
        quality: "he-aac-preview"
      },
      {
        url: base + "/audio/" + encodeURIComponent(itemId) + ".wav?token=demo-secret",
        headers: headers,
        format: "wav",
        codec: "pcm",
        quality: quality || "high"
      }
    ]
  };
}

function resolveLyrics(track) {
  if (!track) return null;
  var entry = LYRICS[track.itemId];
  if (entry) {
    return { title: track.title, artist: track.artist, lrc: entry.lrc, tlyric: entry.tlyric };
  }
  return null;
}

function searchLyrics(query) {
  var q = String(query || "").toLowerCase();
  var out = [];
  for (var i = 0; i < CATALOG.length; i++) {
    var t = CATALOG[i];
    if (LYRICS[t.itemId] && t.title.toLowerCase().indexOf(q) >= 0) {
      out.push({
        id: t.itemId,
        title: t.title,
        artist: t.artist,
        durationMs: t.durationMs,
        lrc: LYRICS[t.itemId].lrc,
        tlyric: LYRICS[t.itemId].tlyric
      });
    }
  }
  return out;
}

function authStart() {
  var sid = "mock-" + String(Date.now());
  host.storage.set("auth_session", sid);
  host.storage.set("auth_polls", "0");
  return {
    sessionId: sid,
    qrText: "musicforev://mock-auth?session=" + sid,
    verificationUrl: "https://example.invalid/device",
    userCode: "EV-2048",
    message: "示例扫码登录：约两次轮询后自动完成授权（不连接任何外部服务）。",
    intervalSec: 1,
    expiresInSec: 120
  };
}

function authPoll(sessionId) {
  var saved = host.storage.get("auth_session");
  if (!saved || saved !== sessionId) {
    return { status: "expired", message: "示例会话已过期，请重新发起。" };
  }
  var count = parseInt(host.storage.get("auth_polls") || "0", 10) + 1;
  host.storage.set("auth_polls", String(count));
  if (count < 2) {
    return { status: "pending", message: "等待确认示例授权…" };
  }
  host.secrets.set("sessionToken", "mock-token-" + sessionId);
  host.storage.delete("auth_session");
  host.storage.delete("auth_polls");
  return { status: "authorized", accountLabel: "Mock Listener", message: "已完成示例授权" };
}

function authLogout() {
  host.secrets.delete("sessionToken");
  host.storage.delete("auth_session");
  host.storage.delete("auth_polls");
  host.log.info("mock listener signed out");
}

module.exports = {
  browse: browse,
  search: search,
  getCollection: getCollection,
  resolveStream: resolveStream,
  resolveLyrics: resolveLyrics,
  searchLyrics: searchLyrics,
  authStart: authStart,
  authPoll: authPoll,
  authLogout: authLogout
};
