"use strict";

var PAGE_SIZE = 18;
var SEARCH_EXPAND_ALBUMS = 2;

var SECTIONS = [
  {
    id: "netlabels",
    title: "独立厂牌精选",
    query: "mediatype:audio AND collection:netlabels"
  },
  {
    id: "ambient",
    title: "氛围与电子",
    query: "mediatype:audio AND collection:netlabels AND (subject:ambient OR subject:electronic OR subject:downtempo)"
  },
  {
    id: "classical",
    title: "古典与钢琴",
    query: "mediatype:audio AND (collection:audio_music OR collection:netlabels) AND (subject:classical OR subject:piano)"
  },
  {
    id: "jazz",
    title: "爵士与蓝调",
    query: "mediatype:audio AND (collection:audio_music OR collection:netlabels) AND (subject:jazz OR subject:blues)"
  },
  {
    id: "live",
    title: "公开现场演出",
    query: "mediatype:audio AND collection:etree"
  }
];

function config() {
  return host.settings.get() || {};
}

function preferredFormat() {
  var pref = String(config().formatPreference || "mp3").toLowerCase();
  if (pref === "flac" || pref === "ogg") {
    return pref;
  }
  return "mp3";
}

function fetchJSON(url) {
  var resp = host.http.fetch({url: url, timeoutMs: 20000});
  var status = resp && typeof resp.status === "number" ? resp.status : 0;
  if (status < 200 || status >= 300) {
    throw new Error("Internet Archive 请求失败：HTTP " + status);
  }
  try {
    return JSON.parse(String(resp.body || "{}"));
  } catch (err) {
    throw new Error("Internet Archive 返回了无法解析的 JSON");
  }
}

function coverURL(identifier) {
  if (!identifier) {
    return "";
  }
  return "https://archive.org/services/img/" + encodeURIComponent(String(identifier));
}

function firstString(val) {
  if (Array.isArray(val)) {
    return val.length > 0 ? String(val[0] || "") : "";
  }
  if (val === null || val === undefined) {
    return "";
  }
  return String(val);
}

function docToCollection(doc) {
  if (!doc || !doc.identifier) {
    return null;
  }
  var id = String(doc.identifier);
  var title = firstString(doc.title) || id;
  var creator = firstString(doc.creator);
  var year = firstString(doc.year);
  var subtitle = creator;
  if (year && subtitle) {
    subtitle = subtitle + " · " + year;
  } else if (year) {
    subtitle = year;
  }
  return {
    id: id,
    kind: "album",
    title: title,
    subtitle: subtitle,
    coverUrl: coverURL(id)
  };
}

function advancedSearch(luceneQuery, page, rows) {
  var p = page > 0 ? page : 1;
  var r = rows > 0 ? rows : PAGE_SIZE;
  var url = "https://archive.org/advancedsearch.php" +
    "?q=" + encodeURIComponent(luceneQuery) +
    "&fl[]=identifier&fl[]=title&fl[]=creator&fl[]=year&fl[]=downloads" +
    "&sort[]=downloads+desc" +
    "&rows=" + String(r) +
    "&page=" + String(p) +
    "&output=json";
  var data = fetchJSON(url);
  var response = (data && data.response) || {};
  var docs = Array.isArray(response.docs) ? response.docs : [];
  var numFound = Number(response.numFound || 0);
  var cols = [];
  for (var i = 0; i < docs.length; i++) {
    var col = docToCollection(docs[i]);
    if (col) {
      cols.push(col);
    }
  }
  return {
    collections: cols,
    hasMore: p * r < numFound
  };
}

function parseDurationMS(raw) {
  if (raw === null || raw === undefined) {
    return 0;
  }
  var s = String(raw).trim();
  if (!s) {
    return 0;
  }
  if (s.indexOf(":") >= 0) {
    var parts = s.split(":");
    var totalSec = 0;
    for (var i = 0; i < parts.length; i++) {
      var n = parseFloat(parts[i]);
      if (!isFinite(n)) {
        return 0;
      }
      totalSec = totalSec * 60 + n;
    }
    return Math.round(totalSec * 1000);
  }
  var sec = parseFloat(s);
  if (!isFinite(sec) || sec <= 0) {
    return 0;
  }
  return Math.round(sec * 1000);
}

function fileExtension(name) {
  var dot = name.lastIndexOf(".");
  if (dot < 0) {
    return "";
  }
  return name.slice(dot + 1).toLowerCase();
}

function fileStem(name) {
  var slash = name.lastIndexOf("/");
  var base = slash >= 0 ? name.slice(slash + 1) : name;
  var dot = base.lastIndexOf(".");
  var stem = dot > 0 ? base.slice(0, dot) : base;
  return stem.toLowerCase();
}

function cleanFileTitle(name) {
  var slash = name.lastIndexOf("/");
  var base = slash >= 0 ? name.slice(slash + 1) : name;
  var dot = base.lastIndexOf(".");
  if (dot > 0) {
    base = base.slice(0, dot);
  }
  return base.replace(/[_]+/g, " ").trim() || name;
}

function extRank(ext, pref) {
  if (ext === pref) {
    return 100;
  }
  if (ext === "mp3") {
    return 80;
  }
  if (ext === "m4a") {
    return 70;
  }
  if (ext === "ogg") {
    return 60;
  }
  if (ext === "flac") {
    return 50;
  }
  if (ext === "wav") {
    return 30;
  }
  return 0;
}

function mimeForExt(ext) {
  switch (ext) {
    case "mp3":
      return "audio/mpeg";
    case "flac":
      return "audio/flac";
    case "ogg":
      return "audio/ogg";
    case "m4a":
      return "audio/mp4";
    case "wav":
      return "audio/wav";
    default:
      return "audio/mpeg";
  }
}

function encodeFilePath(rel) {
  var parts = String(rel).split("/");
  var encoded = [];
  for (var i = 0; i < parts.length; i++) {
    encoded.push(encodeURIComponent(parts[i]));
  }
  return encoded.join("/");
}

function fetchAlbumDetail(identifier) {
  var id = String(identifier || "").trim();
  if (!id) {
    throw new Error("缺少 Internet Archive 专辑标识");
  }
  var data = fetchJSON("https://archive.org/metadata/" + encodeURIComponent(id));
  var meta = (data && data.metadata) || {};
  var files = Array.isArray(data && data.files) ? data.files : [];
  var albumTitle = firstString(meta.title) || id;
  var albumArtist = firstString(meta.creator) || "Internet Archive";
  var desc = firstString(meta.description).replace(/<[^>]+>/g, " ").replace(/\s+/g, " ").trim();
  if (desc.length > 260) {
    desc = desc.slice(0, 260) + "…";
  }

  var pref = preferredFormat();
  var chosenByStem = {};
  var stemOrder = [];

  for (var i = 0; i < files.length; i++) {
    var f = files[i];
    if (!f || !f.name) {
      continue;
    }
    var fname = String(f.name);
    var ext = fileExtension(fname);
    var rank = extRank(ext, pref);
    if (rank <= 0) {
      continue;
    }
    // Skip macOS resource forks or tiny preview/sample artifacts.
    if (fname.indexOf("__MACOSX/") === 0 || fname.indexOf("._") === 0) {
      continue;
    }
    var stem = fileStem(fname);
    var existing = chosenByStem[stem];
    if (!existing) {
      chosenByStem[stem] = {file: f, rank: rank};
      stemOrder.push(stem);
    } else if (rank > existing.rank) {
      chosenByStem[stem] = {file: f, rank: rank};
    }
  }

  var cover = coverURL(id);
  var tracks = [];
  for (var j = 0; j < stemOrder.length; j++) {
    var picked = chosenByStem[stemOrder[j]].file;
    var name = String(picked.name);
    var title = firstString(picked.title) || cleanFileTitle(name);
    var artist = firstString(picked.creator) || firstString(picked.artist) || albumArtist;
    tracks.push({
      itemId: id + "/" + name,
      title: title,
      artist: artist,
      album: albumTitle,
      albumArtist: albumArtist,
      durationMs: parseDurationMS(picked.length),
      coverUrl: cover,
      replayGainDb: 0
    });
  }

  return {
    collection: {
      id: id,
      kind: "album",
      title: albumTitle,
      subtitle: albumArtist,
      description: desc,
      coverUrl: cover
    },
    tracks: tracks,
    hasMore: false
  };
}

function browse(cursor, section) {
  var selected = SECTIONS[0];
  for (var i = 0; i < SECTIONS.length; i++) {
    if (SECTIONS[i].id === section) {
      selected = SECTIONS[i];
      break;
    }
  }
  var page = parseInt(cursor, 10);
  if (!isFinite(page) || page < 1) {
    page = 1;
  }
  var res = advancedSearch(selected.query, page, PAGE_SIZE);
  var sectionTabs = [];
  for (var j = 0; j < SECTIONS.length; j++) {
    sectionTabs.push({id: SECTIONS[j].id, title: SECTIONS[j].title});
  }
  return {
    title: "Internet Archive · " + selected.title,
    section: selected.id,
    sections: sectionTabs,
    tracks: [],
    collections: res.collections,
    nextCursor: res.hasMore ? String(page + 1) : "",
    hasMore: res.hasMore
  };
}

function escapeLucene(text) {
  return String(text || "").replace(/["\\]/g, " ").trim();
}

function search(query, kind, page) {
  var q = escapeLucene(query);
  if (!q) {
    return {tracks: [], collections: [], hasMore: false};
  }
  var p = page > 0 ? page : 1;
  var lucene = 'mediatype:audio AND (collection:netlabels OR collection:audio_music OR collection:etree) AND ("' + q + '" OR title:(' + q + ') OR creator:(' + q + '))';
  var res = advancedSearch(lucene, p, PAGE_SIZE);
  if (kind === "album" || kind === "artist" || kind === "playlist") {
    return {
      collections: res.collections,
      tracks: [],
      hasMore: res.hasMore
    };
  }
  // For track search, expand the top matching albums so users get direct playable tracks alongside matching albums.
  var tracks = [];
  var expandCount = Math.min(res.collections.length, SEARCH_EXPAND_ALBUMS);
  for (var i = 0; i < expandCount; i++) {
    try {
      var detail = fetchAlbumDetail(res.collections[i].id);
      for (var ti = 0; ti < detail.tracks.length && tracks.length < 30; ti++) {
        tracks.push(detail.tracks[ti]);
      }
    } catch (err) {
      // Skip failing individual items without breaking search results.
    }
  }
  return {
    collections: res.collections,
    tracks: tracks,
    hasMore: res.hasMore
  };
}

function getCollection(kind, id, page) {
  return fetchAlbumDetail(id);
}

function resolveStream(itemId, quality) {
  var raw = String(itemId || "");
  var slash = raw.indexOf("/");
  if (slash <= 0 || slash >= raw.length - 1) {
    throw new Error("无效的 Internet Archive 曲目标识：" + raw);
  }
  var identifier = raw.slice(0, slash);
  var fileName = raw.slice(slash + 1);
  var ext = fileExtension(fileName) || "mp3";
  return {
    url: "https://archive.org/download/" + encodeURIComponent(identifier) + "/" + encodeFilePath(fileName),
    format: ext,
    codec: ext,
    quality: ext === "flac" ? "lossless" : "high"
  };
}

module.exports = {
  browse: browse,
  search: search,
  getCollection: getCollection,
  resolveStream: resolveStream
};
