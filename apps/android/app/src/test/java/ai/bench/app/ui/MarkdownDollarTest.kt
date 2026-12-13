package ai.bench.app.ui

import org.intellij.markdown.ast.ASTNode
import org.intellij.markdown.flavours.gfm.GFMFlavourDescriptor
import org.intellij.markdown.parser.MarkdownParser
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** Money in a reply must keep its dollar sign: the GFM parser reads $…$ as math and drops it. */
class MarkdownDollarTest {
    private fun kinds(text: String): List<String> {
        val out = mutableListOf<String>()
        fun walk(n: ASTNode) { out += n.type.name; n.children.forEach(::walk) }
        walk(MarkdownParser(GFMFlavourDescriptor()).buildMarkdownTreeFromString(text))
        return out
    }

    @Test fun theParserTakesTwoDollarAmountsAsMath() {
        // The fault itself, kept as a record of why money text is escaped before rendering.
        assertTrue(kinds("caps each position at \$20 and the day at \$50").any { "MATH" in it.uppercase() })
    }

    @Test fun escapedMoneyIsNotMath() {
        val text = escapeMoneyForMarkdown("caps each position at \$20 and the day at \$50")
        assertFalse(kinds(text).any { "MATH" in it.uppercase() })
    }

    @Test fun codeKeepsItsDollarsAsTheyAre() {
        assertEquals("run `echo \$HOME` and pay \\\$5", escapeMoneyForMarkdown("run `echo \$HOME` and pay \$5"))
        val fence = "```sh\nexport A=\$B\n```\ncosts \$3"
        assertEquals("```sh\nexport A=\$B\n```\ncosts \\\$3", escapeMoneyForMarkdown(fence))
        assertEquals("already \\\$9", escapeMoneyForMarkdown("already \\\$9"))
    }
}
