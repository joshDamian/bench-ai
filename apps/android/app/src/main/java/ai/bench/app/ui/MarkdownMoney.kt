package ai.bench.app.ui

/**
 * The GFM parser reads text between two dollar signs as inline math and drops the signs, so
 * "caps each position at $20 and the day at $50" showed as "at 20 and the day at 50". Every
 * dollar outside code is escaped, so it renders as written; code spans and fences are left
 * exactly as they are, and a dollar that is already escaped stays escaped once.
 */
fun escapeMoneyForMarkdown(text: String): String {
    if ('$' !in text) return text
    val out = StringBuilder(text.length + 8)
    var inFence = false
    for ((i, line) in text.split('\n').withIndex()) {
        if (i > 0) out.append('\n')
        if (line.trimStart().startsWith("```") || line.trimStart().startsWith("~~~")) {
            inFence = !inFence
            out.append(line)
            continue
        }
        if (inFence) { out.append(line); continue }
        var inCode = false
        var j = 0
        while (j < line.length) {
            val ch = line[j]
            when {
                ch == '`' -> { inCode = !inCode; out.append(ch) }
                ch == '\\' && j + 1 < line.length -> { out.append(ch).append(line[j + 1]); j++ }
                ch == '$' && !inCode -> out.append("\\$")
                else -> out.append(ch)
            }
            j++
        }
    }
    return out.toString()
}
