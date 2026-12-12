// Subsonic / Navidrome 音源插件（MusicForEV 插件协议 v1）。
// 认证遵循 Subsonic API 的 token 方案：t = MD5(password + s)。
// 该 MD5 仅用于协议兼容；密码本身只从系统密钥环读取，不写入 SQLite 或日志。
// 所有网络请求经宿主 host.http.fetch 发出，由宿主执行域名白名单、重定向与 SSRF 校验。

var API_VERSION = "1.16.1";
var CLIENT_NAME = "MusicForEV";
var PAGE_SIZE = 20;

function utf8Bytes(input) {
  var text = String(input == null ? "" : input);
  var out = [];
  for (var i = 0; i < text.length; i++) {
    var code = text.charCodeAt(i);
    if (code < 0x80) {
      out.push(code);
    } else if (code < 0x800) {
      out.push(0xc0 | (code >> 6), 0x80 | (code & 0x3f));
    } else if (code >= 0xd800 && code <= 0xdbff && i + 1 < text.length) {
      var next = text.charCodeAt(i + 1);
      var cp = 0x10000 + ((code - 0xd800) << 10) + (next - 0xdc00);
      i++;
      out.push(0xf0 | (cp >> 18), 0x80 | ((cp >> 12) & 0x3f), 0x80 | ((cp >> 6) & 0x3f), 0x80 | (cp & 0x3f));
    } else {
      out.push(0xe0 | (code >> 12), 0x80 | ((code >> 6) & 0x3f), 0x80 | (code & 0x3f));
    }
  }
  return out;
}

function md5Hex(input) {
  var bytes = utf8Bytes(input);
  var length = bytes.length;
  var words = [];
  for (var i = 0; i < length; i++) {
    words[i >> 2] = (words[i >> 2] || 0) | (bytes[i] << ((i % 4) * 8));
  }
  words[length >> 2] = (words[length >> 2] || 0) | (0x80 << ((length % 4) * 8));
  var totalWords = (((length + 8) >> 6) + 1) * 16;
  while (words.length < totalWords) {
    words.push(0);
  }
  words[totalWords - 2] = (length * 8) | 0;
  words[totalWords - 1] = Math.floor(length / 0x20000000) | 0;

  var shifts = [
    7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22,
    5, 9, 14, 20, 5, 9, 14, 20, 5, 9, 14, 20, 5, 9, 14, 20,
    4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23,
    6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21
  ];
  var table = [];
  for (var t = 0; t < 64; t++) {
    table[t] = Math.floor(Math.abs(Math.sin(t + 1)) * 4294967296) | 0;
  }

  var a0 = 0x67452301;
  var b0 = 0xefcdab89;
  var c0 = 0x98badcfe;
  var d0 = 0x10325476;

  for (var offset = 0; offset < words.length; offset += 16) {
    var a = a0;
    var b = b0;
    var c = c0;
    var d = d0;
    for (var step = 0; step < 64; step++) {
      var f;
      var g;
      if (step < 16) {
        f = (b & c) | (~b & d);
        g = step;
      } else if (step < 32) {
        f = (d & b) | (~d & c);
        g = (5 * step + 1) % 16;
      } else if (step < 48) {
        f = b ^ c ^ d;
        g = (3 * step + 5) % 16;
      } else {
        f = c ^ (b | ~d);
        g = (7 * step) % 16;
      }
      var sum = (a + f + table[step] + words[offset + g]) | 0;
      var rotated = (sum << shifts[step]) | (sum >>> (32 - shifts[step]));
      a = d;
      d = c;
      c = b;
      b = (b + rotated) | 0;
    }
    a0 = (a0 + a) | 0;
    b0 = (b0 + b) | 0;
    c0 = (c0 + c) | 0;
    d0 = (d0 + d) | 0;
  }

  function littleEndianHex(value) {
    var out = "";
    for (var i = 0; i < 4; i++) {
      var byte = (value >>> (i * 8)) & 0xff;
      out += (byte < 16 ? "0" : "") + byte.toString(16);
    }
    return out;
  }
  return littleEndianHex(a0) + littleEndianHex(b0) + littleEndianHex(c0) + littleEndianHex(d0);
}

function config() {
  return host.settings.get() || {};
}

function serverBase() {
  var raw = String(config().server || "").trim();
  if (raw === "") {
    throw new Error("请先在插件设置中填写 Subsonic / Navidrome 服务器地址");
  }
  raw = raw.replace(/\/+$/, "");
  if (/\/rest$/i.test(raw)) {
    raw = raw.replace(/\/rest$/i, "");
  }
  return raw;
}

function randomSalt() {
  return host.random.hex(8);
}

function authQuery() {
  var password = host.secrets.get("password");
  if (password === null || password === undefined) {
    throw new Error("请先在插件设置中填写密码（保存到系统密钥环）");
  }
  var salt = randomSalt();
  return "u=" + encodeURIComponent(String(config().username || "")) +
    "&t=" + md5Hex(String(password) + salt) +
    "&s=" + salt +
    "&v=" + API_VERSION +
    "&c=" + CLIENT_NAME +
    "&f=json";
}

function buildURL(method, params) {
  var query = authQuery();
  if (params) {
    for (var key in params) {
      if (!Object.prototype.hasOwnProperty.call(params, key)) {
        continue;
      }
      var value = params[key];
      if (value === undefined || value === null || value === "") {
        continue;
      }
      query += "&" + encodeURIComponent(key) + "=" + encodeURIComponent(String(value));
    }
  }
  return serverBase() + "/rest/" + method + "?" + query;
}

function call(method, params) {
  var response = host.http.fetch({url: buildURL(method, params), timeoutMs: 20000});
  var status = response && typeof response.status === "number" ? response.status : 0;
  if (status < 200 || status >= 300) {
    throw new Error("Subsonic 请求失败：HTTP " + status);
  }
  var data;
  try {
    data = JSON.parse(String(response.body || ""));
  } catch (error) {
    throw new Error("Subsonic 返回了无法解析的 JSON");
  }
  var payload = data && data["subsonic-response"];
  if (!payload) {
    throw new Error("Subsonic 返回格式不符合预期");
  }
  if (payload.status !== "ok") {
    var message = payload.error && payload.error.message ? String(payload.error.message) : "未知错误";
    throw new Error("Subsonic 错误：" + message);
  }
  return payload;
}

function coverArtURL(coverArtId) {
  if (!coverArtId) {
    return "";
  }
  return buildURL("getCoverArt", {id: String(coverArtId), size: "400"});
}

function songToTrack(song) {
  if (!song || String(song.isDir) === "true") {
    return null;
  }
  return {
    itemId: String(song.id || ""),
    title: String(song.title || song.name || "未知曲目"),
    artist: String(song.artist || ""),
    album: String(song.album || ""),
    albumArtist: String(song.albumArtist || ""),
    durationMs: Math.round(Number(song.duration || 0) * 1000),
    coverUrl: coverArtURL(song.coverArt || song.albumId),
    replayGainDb: 0
  };
}

function songsOf(container) {
  if (!container || !container.song) {
    return [];
  }
  var list = container.song;
  var out = [];
  for (var i = 0; i < list.length; i++) {
    var track = songToTrack(list[i]);
    if (track) {
      out.push(track);
    }
  }
  return out;
}

function albumCollection(album) {
  return {
    id: String(album.id || ""),
    kind: "album",
    title: String(album.name || album.title || album.album || "未知专辑"),
    subtitle: String(album.artist || ""),
    coverUrl: coverArtURL(album.coverArt || album.id)
  };
}

function albumsOf(container) {
  if (!container || !container.album) {
    return [];
  }
  var list = container.album;
  var out = [];
  for (var i = 0; i < list.length; i++) {
    var collection = albumCollection(list[i]);
    if (collection.id !== "") {
      out.push(collection);
    }
  }
  return out;
}

function artistsOf(container) {
  if (!container || !container.artist) {
    return [];
  }
  var list = container.artist;
  var out = [];
  for (var i = 0; i < list.length; i++) {
    var artist = list[i];
    if (!artist || !artist.id) {
      continue;
    }
    out.push({
      id: String(artist.id),
      kind: "artist",
      title: String(artist.name || "未知艺人"),
      subtitle: artist.albumCount ? String(artist.albumCount) + " 张专辑" : "",
      coverUrl: coverArtURL(artist.coverArt)
    });
  }
  return out;
}

function playlistsOf(container) {
  if (!container || !container.playlist) {
    return [];
  }
  var list = container.playlist;
  var out = [];
  for (var i = 0; i < list.length; i++) {
    var playlist = list[i];
    if (!playlist || !playlist.id) {
      continue;
    }
    out.push({
      id: String(playlist.id),
      kind: "playlist",
      title: String(playlist.name || "未命名歌单"),
      subtitle: playlist.songCount ? String(playlist.songCount) + " 首" : "",
      coverUrl: coverArtURL(playlist.coverArt)
    });
  }
  return out;
}

function browse(cursor, section) {
  var active = section || "newest";
  var offset = parseInt(cursor, 10);
  if (!isFinite(offset) || offset < 0) {
    offset = 0;
  }
  var out = {
    title: "Subsonic / Navidrome",
    sections: [
      {id: "newest", title: "最新专辑"},
      {id: "recent", title: "最近播放"},
      {id: "frequent", title: "常听专辑"},
      {id: "random", title: "随机曲目"},
      {id: "starred", title: "我的收藏"}
    ],
    tracks: [],
    collections: [],
    nextCursor: "",
    hasMore: false
  };

  if (active === "random") {
    out.tracks = songsOf(call("getRandomSongs", {size: String(PAGE_SIZE)}).randomSongs);
    return out;
  }
  if (active === "starred") {
    var starred = call("getStarred2", {});
    out.tracks = songsOf(starred.starred2);
    out.collections = albumsOf(starred.starred2);
    return out;
  }

  var listType = active === "recent" ? "recent" : active === "frequent" ? "frequent" : "newest";
  var albumList = call("getAlbumList2", {type: listType, size: String(PAGE_SIZE), offset: String(offset)});
  out.collections = albumsOf(albumList.albumList2);
  if (out.collections.length >= PAGE_SIZE) {
    out.nextCursor = String(offset + PAGE_SIZE);
    out.hasMore = true;
  }
  return out;
}

function search(query, kind, page) {
  var currentPage = page > 0 ? page : 1;
  var offset = String((currentPage - 1) * PAGE_SIZE);
  var text = String(query || "");
  if (kind === "playlist") {
    var all = playlistsOf(call("getPlaylists", {}).playlists);
    var lowered = text.toLowerCase();
    var match = [];
    for (var i = 0; i < all.length; i++) {
      if (lowered === "" || all[i].title.toLowerCase().indexOf(lowered) >= 0) {
        match.push(all[i]);
      }
    }
    var start = (currentPage - 1) * PAGE_SIZE;
    return {
      collections: match.slice(start, start + PAGE_SIZE),
      tracks: [],
      hasMore: start + PAGE_SIZE < match.length
    };
  }
  var result = call("search3", {
    query: text,
    songCount: String(PAGE_SIZE),
    songOffset: offset,
    albumCount: String(PAGE_SIZE),
    albumOffset: offset,
    artistCount: String(PAGE_SIZE),
    artistOffset: offset
  }).searchResult3 || {};
  if (kind === "album") {
    var albums = albumsOf(result);
    return {collections: albums, tracks: [], hasMore: albums.length >= PAGE_SIZE};
  }
  if (kind === "artist") {
    var artists = artistsOf(result);
    return {collections: artists, tracks: [], hasMore: artists.length >= PAGE_SIZE};
  }
  var tracks = songsOf(result);
  return {collections: [], tracks: tracks, hasMore: tracks.length >= PAGE_SIZE};
}

function getCollection(kind, id, page) {
  if (kind === "album") {
    var album = call("getAlbum", {id: id}).album || {};
    return {
      collection: albumCollection(album),
      tracks: songsOf(album),
      hasMore: false
    };
  }
  if (kind === "artist") {
    var artist = call("getArtist", {id: id}).artist || {};
    var tracks = [];
    try {
      tracks = songsOf(call("getTopSongs", {artist: artist.name, count: "50"}).topSongs);
    } catch (error) {
      tracks = [];
    }
    if (tracks.length === 0 && artist.album && artist.album.length > 0) {
      // Stock Navidrome servers without Last.fm often return empty getTopSongs; fall back to artist albums.
      var maxAlbums = Math.min(artist.album.length, 5);
      for (var ai = 0; ai < maxAlbums; ai++) {
        var al = artist.album[ai];
        if (!al || !al.id) {
          continue;
        }
        try {
          var albumDetail = call("getAlbum", {id: String(al.id)}).album || {};
          var albumSongs = songsOf(albumDetail);
          for (var si = 0; si < albumSongs.length; si++) {
            tracks.push(albumSongs[si]);
          }
        } catch (error) {
          // Skip individual album errors so remaining artist tracks still load.
        }
      }
    }
    return {
      collection: {
        id: String(artist.id || id),
        kind: "artist",
        title: String(artist.name || "未知艺人"),
        subtitle: artist.albumCount ? String(artist.albumCount) + " 张专辑" : "",
        coverUrl: coverArtURL(artist.coverArt)
      },
      tracks: tracks,
      hasMore: false
    };
  }
  if (kind === "playlist") {
    var playlist = call("getPlaylist", {id: id}).playlist || {};
    var entries = playlist.entry || [];
    var tracks = [];
    for (var i = 0; i < entries.length; i++) {
      var track = songToTrack(entries[i]);
      if (track) {
        tracks.push(track);
      }
    }
    return {
      collection: {
        id: String(playlist.id || id),
        kind: "playlist",
        title: String(playlist.name || "未命名歌单"),
        subtitle: playlist.songCount ? String(playlist.songCount) + " 首" : "",
        coverUrl: coverArtURL(playlist.coverArt)
      },
      tracks: tracks,
      hasMore: false
    };
  }
  throw new Error("Subsonic 插件不支持该集合类型：" + String(kind));
}

function resolveStream(itemId, quality) {
  var cfg = config();
  var params = {id: itemId};
  var maxBitRate = String(cfg.maxBitRate || "0").trim();
  if (maxBitRate !== "" && maxBitRate !== "0") {
    params.maxBitRate = maxBitRate;
  }
  return {
    url: buildURL("stream", params),
    quality: quality || String(cfg.quality || "high")
  };
}

function resolveLyrics(track) {
  var payload = null;
  if (!track.sourceId || track.sourceId === "subsonic") {
    try {
      payload = call("getLyricsBySongId", {id: track.itemId});
    } catch (error) {
      payload = null;
    }
  }
  var structured = payload && payload.lyricsList && payload.lyricsList.structuredLyrics;
  if (structured && structured.length > 0) {
    var selected = structured[0];
    var rawLines = selected.line || [];
    var lines = [];
    for (var i = 0; i < rawLines.length; i++) {
      var start = Number(rawLines[i].start);
      if (!isFinite(start) || start < 0) {
        start = 0;
      }
      lines.push({startMs: start, text: String(rawLines[i].value || "")});
    }
    if (lines.length > 0) {
      return {
        title: String(track.title || ""),
        artist: String(track.artist || ""),
        format: selected.synced ? "lrc" : "plain",
        lines: lines
      };
    }
  }
  try {
    var legacy = call("getLyrics", {artist: track.artist, title: track.title});
    var rawLyrics = legacy && legacy.lyrics;
    var text = "";
    if (typeof rawLyrics === "string") {
      text = rawLyrics;
    } else if (rawLyrics && typeof rawLyrics === "object" && typeof rawLyrics.value === "string") {
      text = rawLyrics.value;
    }
    if (text && text.trim() !== "") {
      var parts = text.replace(/\r\n/g, "\n").split("\n");
      var plainLines = [];
      for (var j = 0; j < parts.length; j++) {
        if (parts[j].trim() !== "") {
          plainLines.push({startMs: 0, text: parts[j]});
        }
      }
      if (plainLines.length > 0) {
        return {
          title: String(track.title || ""),
          artist: String(track.artist || ""),
          format: "plain",
          lines: plainLines
        };
      }
    }
  } catch (error) {
    // Older servers may not implement getLyrics; treat as no lyrics.
  }
  return null;
}

module.exports = {
  browse: browse,
  search: search,
  getCollection: getCollection,
  resolveStream: resolveStream,
  resolveLyrics: resolveLyrics
};
