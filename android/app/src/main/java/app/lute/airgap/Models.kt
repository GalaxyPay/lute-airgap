package app.lute.airgap

import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject

// What the Go core returns, parsed from its JSON (signer/mobile). The core
// has already made every text safe to show; the UI lays it out.

/** [path] is where an "xhd" account lies under its phrase; empty for other types. */
data class Account(val addr: String, val type: String, val typeLabel: String, val name: String, val path: String = "") {
    val hd: Boolean get() = type == "xhd"

    companion object {
        fun parse(o: JSONObject) = Account(
            addr = o.getString("addr"),
            type = o.getString("type"),
            typeLabel = o.optString("typeLabel", o.getString("type")),
            name = o.optString("name", ""),
            path = o.optString("path", ""),
        )

        fun list(json: String) = JSONArray(json).objects().map(::parse)
    }
}

/** A new key to write down. [quiz] numbers words from 1. */
data class NewKey(val words: List<String>, val addr: String, val typeLabel: String, val quiz: List<Int>) {
    companion object {
        fun parse(json: String) = JSONObject(json).let { o ->
            NewKey(o.getJSONArray("words").strings(), o.getString("addr"), o.getString("typeLabel"), o.getJSONArray("quiz").ints())
        }
    }
}

data class Network(val name: String, val known: Boolean, val unit: String)

/** [name] is set when [value] is the address of an account on this phone. */
data class Field(val label: String, val value: String, val address: Boolean, val name: String = "")

data class Group(val position: Int, val size: Int)

/**
 * A warning from the core. [danger] ones are red and must be acknowledged
 * before signing; the others are cautions, amber, and need nothing more.
 */
data class Warning(val text: String, val danger: Boolean)

enum class TxnStatus { Sign, NoKey, Context }

data class Txn(
    val kind: String,
    val headline: String,
    val status: TxnStatus,
    val signer: String,
    val group: Group?,
    val warnings: List<Warning>,
    val fields: List<Field>,
    /** The transaction as indented JSON, printable ASCII only: for the raw view. */
    val raw: String = "",
)

/**
 * A sign-in (an ARC-60 data request): one message to sign, not a
 * transaction. [status] is Sign or NoKey; its warnings are the review's.
 */
data class DataReview(
    val headline: String,
    val status: TxnStatus,
    val signer: String,
    val fields: List<Field>,
    /** The message as indented JSON, printable ASCII only: for the raw view. */
    val raw: String = "",
)

/**
 * A reviewed request: transactions in [txns], or a sign-in in [data], when
 * [network], [fee] and [txns] are empty.
 */
data class Review(
    val id: String,
    val request: String,
    val network: Network,
    val toSign: Int,
    val total: Int,
    val fee: String,
    /** About the request as a whole. */
    val warnings: List<Warning>,
    val flagged: Int,
    /** Signing also needs each danger warning acknowledged. */
    val needsCare: Boolean,
    val canSign: Boolean,
    val txns: List<Txn>,
    val data: DataReview? = null,
) {
    companion object {
        fun parse(json: String): Review {
            val o = JSONObject(json)
            // Fields that decide what is shown in red or as known, the
            // warnings, and the kinds and statuses are read strictly: a
            // missing or unknown one is an error, never a default.
            val net = o.getJSONObject("network")
            return Review(
                id = o.getString("id"),
                request = o.getString("request"),
                network = Network(net.getString("name"), net.getBoolean("known"), net.getString("unit")),
                toSign = o.getInt("toSign"),
                total = o.getInt("total"),
                fee = o.optString("fee", ""),
                warnings = o.getJSONArray("warnings").warnings(),
                flagged = o.getInt("flagged"),
                needsCare = o.getBoolean("needsCare"),
                canSign = o.getBoolean("canSign"),
                txns = o.getJSONArray("txns").objects().map { t ->
                    Txn(
                        kind = t.getString("kind"),
                        headline = t.getString("headline"),
                        status = status(t.getString("status")),
                        signer = t.optString("signer", ""),
                        group = t.optJSONObject("group")?.let { Group(it.getInt("position"), it.getInt("size")) },
                        warnings = t.getJSONArray("warnings").warnings(),
                        fields = t.getJSONArray("fields").fields(),
                        raw = t.optString("raw", ""),
                    )
                },
                data = when (val kind = o.getString("kind")) {
                    "txns" -> null
                    "data" -> o.getJSONObject("data")
                    else -> throw JSONException("unknown review kind $kind")
                }?.let { d ->
                    DataReview(
                        headline = d.getString("headline"),
                        status = status(d.getString("status")),
                        signer = d.optString("signer", ""),
                        fields = d.getJSONArray("fields").fields(),
                        raw = d.optString("raw", ""),
                    )
                },
            )
        }
    }
}

enum class Level { Block, Warn, Ok }

data class Finding(val level: Level, val text: String)

/** The core's verdict on the phone: [ok] false keeps the keys locked. */
data class Policy(val ok: Boolean, val lockedDown: Boolean, val findings: List<Finding>) {
    companion object {
        fun parse(json: String): Policy {
            val o = JSONObject(json)
            return Policy(
                ok = o.getBoolean("ok"),
                lockedDown = o.getBoolean("lockedDown"),
                findings = o.getJSONArray("findings").objects().map {
                    Finding(
                        when (it.getString("level")) {
                            "block" -> Level.Block
                            "warn" -> Level.Warn
                            "ok" -> Level.Ok
                            // Never read as "ok": a level this app does
                            // not know may be one that locks the keys.
                            else -> throw JSONException("unknown policy level")
                        },
                        it.getString("text"),
                    )
                },
            )
        }
    }
}

private fun JSONArray.objects() = (0 until length()).map { getJSONObject(it) }

private fun JSONArray.strings() = (0 until length()).map { getString(it) }

private fun JSONArray.warnings() = objects().map { Warning(it.getString("text"), it.getBoolean("danger")) }

private fun JSONArray.fields() = objects().map {
    Field(it.getString("label"), it.getString("value"), it.getBoolean("address"), it.optString("name", ""))
}

private fun status(s: String) = when (s) {
    "sign" -> TxnStatus.Sign
    "noKey" -> TxnStatus.NoKey
    "context" -> TxnStatus.Context
    else -> throw JSONException("unknown status $s")
}

private fun JSONArray.ints() = (0 until length()).map { getInt(it) }
