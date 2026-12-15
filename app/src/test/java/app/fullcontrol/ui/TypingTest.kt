package app.fullcontrol.ui

import org.junit.Assert.assertEquals
import org.junit.Test

class TypingTest {
    @Test fun typingALetterSendsJustThatLetter() = assertEquals("c", typingDiff("ab", "abc"))

    @Test fun typingIntoAnEmptyBox() = assertEquals("h", typingDiff("", "h"))

    @Test fun deletingSendsOneBackspacePerCharacter() {
        assertEquals("\b", typingDiff("abc", "ab"))
        assertEquals("\b\b\b", typingDiff("abc", ""))
    }

    @Test fun replacingTheEndOfAWordSendsTheMinimum() {
        // autocorrect turning "teh" into "the": remove two characters, type two
        assertEquals("\b\bhe", typingDiff("teh", "the"))
    }

    @Test fun noChangeSendsNothing() = assertEquals("", typingDiff("same", "same"))

    @Test fun anEmojiIsOneBackspaceAndNeverCutInHalf() {
        assertEquals("\b", typingDiff("hi 😀", "hi "))
        assertEquals("\b😎", typingDiff("hi 😀", "hi 😎"))
    }

    @Test fun pastingSeveralCharacters() = assertEquals("lo wo", typingDiff("hel", "hello wo"))
}
