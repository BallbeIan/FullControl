import Foundation

/// What to send to the PC so that what it has typed goes from `previous` to `next`, as text for the agent: backspaces
/// ("\u{8}", one per character that has to go) followed by the new characters. Typing a letter sends just that letter,
/// deleting sends one backspace, and replacing a word (autocorrect) sends the minimum needed. Empty means no change.
func typingDiff(_ previous: String, _ next: String) -> String {
    let old = Array(previous.unicodeScalars)
    let new = Array(next.unicodeScalars)
    var common = 0
    while common < min(old.count, new.count) && old[common] == new[common] { common += 1 }
    var out = String(repeating: "\u{8}", count: old.count - common)
    out.unicodeScalars.append(contentsOf: new[common...])
    return out
}
