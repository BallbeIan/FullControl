package app.fullcontrol.ui

/**
 * What to send to the PC so that what it has typed goes from [previous] to [next], as text for the agent: backspaces
 * ("\b", one per character that has to go) followed by the new characters. Typing a letter sends just that letter,
 * deleting sends one backspace, and replacing a word (autocorrect) sends the minimum needed. An empty result means no change.
 */
fun typingDiff(previous: String, next: String): String {
    var common = 0
    val limit = minOf(previous.length, next.length)
    while (common < limit && previous[common] == next[common]) common++
    // never cut a pair of UTF-16 units (an emoji) in half
    if (common > 0 && Character.isHighSurrogate(previous[common - 1])) common--
    val removed = previous.codePointCount(common, previous.length)
    return "\b".repeat(removed) + next.substring(common)
}
