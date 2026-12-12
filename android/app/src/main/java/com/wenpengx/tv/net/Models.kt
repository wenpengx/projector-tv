package com.wenpengx.tv.net

import kotlinx.serialization.Serializable

@Serializable
data class Progress(val ep: Int = 0, val epName: String = "", val pos: Long = 0, val dur: Long = 0)

@Serializable
data class Card(
    val id: Long,
    val title: String,
    val year: Int = 0,
    val cat: String = "",
    val genre: String = "",
    val area: String = "",
    val poster: String = "",
    val score: Double = 0.0,
    val remarks: String = "",
    val desc: String = "",
    val progress: Progress? = null,
    val updated: Boolean = false,
) {
    /** "2024 · 美国 · 动作" 这样的一行信息。 */
    fun meta(): String {
        val a = area.split(',', '，', '/', ' ').firstOrNull { it.isNotBlank() }
        val g = genre.takeIf { it.isNotBlank() && (a == null || !a.contains(it)) }
        return listOfNotNull(year.takeIf { it > 0 }?.toString(), a, g).joinToString("  ·  ")
    }
}

@Serializable
data class Row(val key: String, val title: String, val items: List<Card> = emptyList())

@Serializable
data class HomeResp(val rows: List<Row> = emptyList())

@Serializable
data class Cat(val code: String, val name: String, val count: Long = 0)

@Serializable
data class CatsResp(val cats: List<Cat> = emptyList(), val liveChannels: Long = 0)

@Serializable
data class GenresResp(val genres: List<String> = emptyList())

@Serializable
data class PageResp(val items: List<Card> = emptyList(), val page: Int = 1, val more: Boolean = false)

@Serializable
data class Episode(val n: String = "", val u: String)

@Serializable
data class Group(val f: String = "", val e: List<Episode> = emptyList())

@Serializable
data class Source(
    val sid: Int,
    val name: String = "",
    val latency: Int = 0,
    val remarks: String = "",
    val episodes: Int = 0,
    val groups: List<Group> = emptyList(),
) {
    /** 集数最多的那条线路。 */
    fun best(): Group? = groups.maxByOrNull { it.e.size }
}

@Serializable
data class Skip(val intro: Int = 0, val outro: Int = 0)

/** 同一系列的一季（一部）。 */
@Serializable
data class Season(val id: Long, val label: String, val title: String = "", val poster: String = "", val current: Boolean = false)

@Serializable
data class Detail(
    val id: Long,
    val title: String,
    val year: Int = 0,
    val cat: String = "",
    val genre: String = "",
    val area: String = "",
    val poster: String = "",
    val score: Double = 0.0,
    val remarks: String = "",
    val desc: String = "",
    val progress: Progress? = null,
    val lang: String = "",
    val director: String = "",
    val actors: String = "",
    val episodes: Int = 0,
    val sources: List<Source> = emptyList(),
    val favorite: Boolean = false,
    val skip: Skip = Skip(),
    val seasons: List<Season> = emptyList(),
) {
    fun card() = Card(id, title, year, cat, genre, area, poster, score, remarks, desc, progress)

    /** 分集列表：取第一条线路（服务器已按集数多、速度快排好）。 */
    fun episodeNames(): List<String> = sources.firstOrNull()?.best()?.e?.map { it.n } ?: emptyList()

    val isSeries get() = episodeNames().size > 1
}

@Serializable
data class LiveChannel(val id: Int, val name: String, val logo: String = "", val urls: List<String> = emptyList())

@Serializable
data class LiveGroup(val name: String, val channels: List<LiveChannel> = emptyList())

@Serializable
data class LiveResp(val groups: List<LiveGroup> = emptyList())

@Serializable
data class SourceStatus(
    val name: String,
    val kind: String = "",
    val status: String = "",
    val note: String = "",
    val latency: Int = 0,
    val fullDone: Boolean = false,
    val page: Int = 0,
    val pages: Int = 0,
    val count: Long = 0,
)

@Serializable
data class SourcesResp(val sources: List<SourceStatus> = emptyList())

@Serializable
data class AppRelease(val versionCode: Int, val versionName: String, val notes: String = "", val sha256: String = "", val size: Long = 0)

@Serializable
data class PairResp(val token: String)
