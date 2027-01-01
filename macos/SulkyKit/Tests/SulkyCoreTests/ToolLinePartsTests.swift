import SulkyKit
import Testing

/// A tool call's title as verb, argument and counts (ToolLineParts), as
/// the activity line and the subagent strip read it.
struct ToolLinePartsTests {
    /// Real tool lines from the transcript.
    @Test func realToolLines() {
        #expect(ToolLineParts.split("Edit src/cart/tax.ts +12 −3") == ("Edit", "src/cart/tax.ts", "+12", "−3"))
        #expect(ToolLineParts.split("Edit test/cart/cart.test.ts +2") == ("Edit", "test/cart/cart.test.ts", "+2", ""))
        #expect(ToolLineParts.split("Run npm test") == ("Run", "npm test", "", ""))
        #expect(ToolLineParts.split("Read src/cart/line.ts") == ("Read", "src/cart/line.ts", "", ""))
        #expect(ToolLineParts.split("Bash grep -rn lineTax src") == ("Bash", "grep -rn lineTax src", "", ""))
    }

    /// A verb without an argument keeps the whole title as the verb.
    @Test func aVerbWithoutAnArgument() {
        #expect(ToolLineParts.split("Bash") == ("Bash", "", "", ""))
    }

    /// A decision keeps its words; the part after the last “ · ” is the
    /// command.
    @Test func aDecisionKeepsItsWords() {
        #expect(ToolLineParts.split("Allowed by policy “lint” · npm run lint")
                == ("Allowed by policy “lint” ·", "npm run lint", "", ""))
    }

    /// A call's own title knows no decision: a “ · ” inside the command
    /// stays in the argument, the verb one word.
    @Test func aCallKeepsItsDotInTheArgument() {
        #expect(ToolLineParts.splitCall(#"git grep -n "help · " macos"#) == ("git", #"grep -n "help · " macos"#, "", ""))
        #expect(ToolLineParts.splitCall("Edit src/cart/tax.ts +12 −3") == ("Edit", "src/cart/tax.ts", "+12", "−3"))
    }
}
