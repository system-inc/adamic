package lint

import "testing"

// One independently discoverable mutant and product declaration per registered rule.

func TestMutantsAdamicNoTypePredicate(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "adamic-no-type-predicate")
}

func TestProduct_LintMutantAdamicNoTypePredicate(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "adamic-no-type-predicate")
}

func TestMutantsBaseBoundaryNoGlobalContainer(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "base-boundary-no-global-container")
}

func TestProduct_LintMutantBaseBoundaryNoGlobalContainer(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "base-boundary-no-global-container")
}

func TestMutantsBaseConsistencyNoConsole(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "base-consistency-no-console")
}

func TestProduct_LintMutantBaseConsistencyNoConsole(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "base-consistency-no-console")
}

func TestMutantsBaseConsistencyNoHandBuiltDeclaredError(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "base-consistency-no-hand-built-declared-error")
}

func TestProduct_LintMutantBaseConsistencyNoHandBuiltDeclaredError(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "base-consistency-no-hand-built-declared-error")
}

func TestMutantsBaseConsistencyRequirePaginationArgumentName(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "base-consistency-require-pagination-argument-name")
}

func TestProduct_LintMutantBaseConsistencyRequirePaginationArgumentName(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "base-consistency-require-pagination-argument-name")
}

func TestMutantsEqeqeq(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "eqeqeq")
}

func TestProduct_LintMutantEqeqeq(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "eqeqeq")
}

func TestMutantsMaxClassesPerFile(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "max-classes-per-file")
}

func TestProduct_LintMutantMaxClassesPerFile(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "max-classes-per-file")
}

func TestMutantsMaxDepth(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "max-depth")
}

func TestProduct_LintMutantMaxDepth(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "max-depth")
}

func TestMutantsMaxNestedCallbacks(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "max-nested-callbacks")
}

func TestProduct_LintMutantMaxNestedCallbacks(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "max-nested-callbacks")
}

func TestMutantsNexusConsistencyNoAbbreviatedIdentifier(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "nexus-consistency-no-abbreviated-identifier")
}

func TestProduct_LintMutantNexusConsistencyNoAbbreviatedIdentifier(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "nexus-consistency-no-abbreviated-identifier")
}

func TestMutantsNexusConsistencyNoAmbiguousIdentifier(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "nexus-consistency-no-ambiguous-identifier")
}

func TestProduct_LintMutantNexusConsistencyNoAmbiguousIdentifier(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "nexus-consistency-no-ambiguous-identifier")
}

func TestMutantsNexusConsistencyNoEnum(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "nexus-consistency-no-enum")
}

func TestProduct_LintMutantNexusConsistencyNoEnum(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "nexus-consistency-no-enum")
}

func TestMutantsNexusConsistencyNoForIn(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "nexus-consistency-no-for-in")
}

func TestProduct_LintMutantNexusConsistencyNoForIn(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "nexus-consistency-no-for-in")
}

func TestMutantsNexusConsistencyNoLongLineComment(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "nexus-consistency-no-long-line-comment")
}

func TestProduct_LintMutantNexusConsistencyNoLongLineComment(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "nexus-consistency-no-long-line-comment")
}

func TestMutantsNexusConsistencyNoMultilineArrowFunction(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "nexus-consistency-no-multiline-arrow-function")
}

func TestProduct_LintMutantNexusConsistencyNoMultilineArrowFunction(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "nexus-consistency-no-multiline-arrow-function")
}

func TestMutantsNexusConsistencyNoShouting(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "nexus-consistency-no-shouting")
}

func TestProduct_LintMutantNexusConsistencyNoShouting(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "nexus-consistency-no-shouting")
}

func TestMutantsNexusConsistencyNoSingleLineJsdoc(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "nexus-consistency-no-single-line-jsdoc")
}

func TestProduct_LintMutantNexusConsistencyNoSingleLineJsdoc(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "nexus-consistency-no-single-line-jsdoc")
}

func TestMutantsNexusConsistencyNoStutteringName(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "nexus-consistency-no-stuttering-name")
}

func TestProduct_LintMutantNexusConsistencyNoStutteringName(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "nexus-consistency-no-stuttering-name")
}

func TestMutantsNexusConsistencyRequireTypeSuffix(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "nexus-consistency-require-type-suffix")
}

func TestProduct_LintMutantNexusConsistencyRequireTypeSuffix(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "nexus-consistency-require-type-suffix")
}

func TestMutantsNoAwaitInLoop(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-await-in-loop")
}

func TestProduct_LintMutantNoAwaitInLoop(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-await-in-loop")
}

func TestMutantsNoBitwise(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-bitwise")
}

func TestProduct_LintMutantNoBitwise(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-bitwise")
}

func TestMutantsNoCaller(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-caller")
}

func TestProduct_LintMutantNoCaller(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-caller")
}

func TestMutantsNoContinue(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-continue")
}

func TestProduct_LintMutantNoContinue(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-continue")
}

func TestMutantsNoDebugger(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-debugger")
}

func TestProduct_LintMutantNoDebugger(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-debugger")
}

func TestMutantsNoDivRegex(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-div-regex")
}

func TestProduct_LintMutantNoDivRegex(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-div-regex")
}

func TestMutantsNoDuplicateCase(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-duplicate-case")
}

func TestProduct_LintMutantNoDuplicateCase(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-duplicate-case")
}

func TestMutantsNoEmpty(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-empty")
}

func TestProduct_LintMutantNoEmpty(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-empty")
}

func TestMutantsNoEmptyCharacterClass(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-empty-character-class")
}

func TestProduct_LintMutantNoEmptyCharacterClass(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-empty-character-class")
}

func TestMutantsNoEmptyPattern(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-empty-pattern")
}

func TestProduct_LintMutantNoEmptyPattern(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-empty-pattern")
}

func TestMutantsNoEmptyStaticBlock(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-empty-static-block")
}

func TestProduct_LintMutantNoEmptyStaticBlock(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-empty-static-block")
}

func TestMutantsNoExAssign(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-ex-assign")
}

func TestProduct_LintMutantNoExAssign(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-ex-assign")
}

func TestMutantsNoIterator(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-iterator")
}

func TestProduct_LintMutantNoIterator(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-iterator")
}

func TestMutantsNoLabels(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-labels")
}

func TestProduct_LintMutantNoLabels(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-labels")
}

func TestMutantsNoMultiAssign(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-multi-assign")
}

func TestProduct_LintMutantNoMultiAssign(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-multi-assign")
}

func TestMutantsNoNegatedCondition(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-negated-condition")
}

func TestProduct_LintMutantNoNegatedCondition(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-negated-condition")
}

func TestMutantsNoNew(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-new")
}

func TestProduct_LintMutantNoNew(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-new")
}

func TestMutantsNoOctalEscape(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-octal-escape")
}

func TestProduct_LintMutantNoOctalEscape(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-octal-escape")
}

func TestMutantsNoPlusplus(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-plusplus")
}

func TestProduct_LintMutantNoPlusplus(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-plusplus")
}

func TestMutantsNoProto(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-proto")
}

func TestProduct_LintMutantNoProto(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-proto")
}

func TestMutantsNoReturnAssign(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-return-assign")
}

func TestProduct_LintMutantNoReturnAssign(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-return-assign")
}

func TestMutantsNoScriptUrl(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-script-url")
}

func TestProduct_LintMutantNoScriptUrl(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-script-url")
}

func TestMutantsNoSelfCompare(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-self-compare")
}

func TestProduct_LintMutantNoSelfCompare(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-self-compare")
}

func TestMutantsNoSequences(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-sequences")
}

func TestProduct_LintMutantNoSequences(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-sequences")
}

func TestMutantsNoSparseArrays(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-sparse-arrays")
}

func TestProduct_LintMutantNoSparseArrays(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-sparse-arrays")
}

func TestMutantsNoTemplateCurlyInString(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-template-curly-in-string")
}

func TestProduct_LintMutantNoTemplateCurlyInString(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-template-curly-in-string")
}

func TestMutantsNoUnderscoreDangle(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-underscore-dangle")
}

func TestProduct_LintMutantNoUnderscoreDangle(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-underscore-dangle")
}

func TestMutantsNoUnexpectedMultiline(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-unexpected-multiline")
}

func TestProduct_LintMutantNoUnexpectedMultiline(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-unexpected-multiline")
}

func TestMutantsNoUnneededTernary(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-unneeded-ternary")
}

func TestProduct_LintMutantNoUnneededTernary(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-unneeded-ternary")
}

func TestMutantsNoUnsafeFinally(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-unsafe-finally")
}

func TestProduct_LintMutantNoUnsafeFinally(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-unsafe-finally")
}

func TestMutantsNoUnsafeNegation(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-unsafe-negation")
}

func TestProduct_LintMutantNoUnsafeNegation(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-unsafe-negation")
}

func TestMutantsNoUnsafeOptionalChaining(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-unsafe-optional-chaining")
}

func TestProduct_LintMutantNoUnsafeOptionalChaining(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-unsafe-optional-chaining")
}

func TestMutantsNoUnusedPrivateClassMembers(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-unused-private-class-members")
}

func TestProduct_LintMutantNoUnusedPrivateClassMembers(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-unused-private-class-members")
}

func TestMutantsNoUselessCatch(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-useless-catch")
}

func TestProduct_LintMutantNoUselessCatch(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-useless-catch")
}

func TestMutantsNoUselessConcat(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-useless-concat")
}

func TestProduct_LintMutantNoUselessConcat(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-useless-concat")
}

func TestMutantsNoUselessConstructor(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-useless-constructor")
}

func TestProduct_LintMutantNoUselessConstructor(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-useless-constructor")
}

func TestMutantsNoVarKeyword(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-var")
}

func TestProduct_LintMutantNoVarKeyword(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-var")
}

func TestMutantsNoWarningComments(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-warning-comments")
}

func TestProduct_LintMutantNoWarningComments(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-warning-comments")
}

func TestMutantsNoWith(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-with")
}

func TestProduct_LintMutantNoWith(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-with")
}

func TestMutantsPreferDestructuring(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "prefer-destructuring")
}

func TestProduct_LintMutantPreferDestructuring(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "prefer-destructuring")
}

func TestMutantsPreferTemplate(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "prefer-template")
}

func TestProduct_LintMutantPreferTemplate(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "prefer-template")
}

func TestMutantsReactForwardRefUsesReference(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "react-forward-ref-uses-ref")
}

func TestProduct_LintMutantReactForwardRefUsesReference(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "react-forward-ref-uses-ref")
}

func TestMutantsReactJsxNoCommentTextnodes(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "react-jsx-no-comment-textnodes")
}

func TestProduct_LintMutantReactJsxNoCommentTextnodes(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "react-jsx-no-comment-textnodes")
}

func TestMutantsReactNoFindDomNode(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "react-no-find-dom-node")
}

func TestProduct_LintMutantReactNoFindDomNode(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "react-no-find-dom-node")
}

func TestMutantsReactNoIsMounted(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "react-no-is-mounted")
}

func TestProduct_LintMutantReactNoIsMounted(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "react-no-is-mounted")
}

func TestMutantsReactNoRedundantShouldComponentUpdate(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "react-no-redundant-should-component-update")
}

func TestProduct_LintMutantReactNoRedundantShouldComponentUpdate(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "react-no-redundant-should-component-update")
}

func TestMutantsRequireYield(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "require-yield")
}

func TestProduct_LintMutantRequireYield(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "require-yield")
}

func TestMutantsTypescriptAdjacentOverloadSignatures(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "typescript-adjacent-overload-signatures")
}

func TestProduct_LintMutantTypescriptAdjacentOverloadSignatures(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "typescript-adjacent-overload-signatures")
}

func TestMutantsTypescriptInitDeclarations(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "typescript-init-declarations")
}

func TestProduct_LintMutantTypescriptInitDeclarations(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "typescript-init-declarations")
}

func TestMutantsTypescriptMethodSignatureStyle(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "typescript-method-signature-style")
}

func TestProduct_LintMutantTypescriptMethodSignatureStyle(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "typescript-method-signature-style")
}

func TestMutantsTypescriptNoThisAlias(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "typescript-no-this-alias")
}

func TestProduct_LintMutantTypescriptNoThisAlias(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "typescript-no-this-alias")
}

func TestMutantsTypescriptNoWrapperObjectTypes(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "typescript-no-wrapper-object-types")
}

func TestProduct_LintMutantTypescriptNoWrapperObjectTypes(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "typescript-no-wrapper-object-types")
}

func TestMutantsTypescriptPreferLiteralEnumMember(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "typescript-prefer-literal-enum-member")
}

func TestProduct_LintMutantTypescriptPreferLiteralEnumMember(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "typescript-prefer-literal-enum-member")
}

func TestMutantsUnicodeBom(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "unicode-bom")
}

func TestProduct_LintMutantUnicodeBom(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "unicode-bom")
}

func TestMutantsVarDeclarationsOnTop(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "vars-on-top")
}

func TestProduct_LintMutantVarDeclarationsOnTop(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "vars-on-top")
}

func TestMutantsNoConditionAssign(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-cond-assign")
}

func TestProduct_LintMutantNoConditionAssign(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-cond-assign")
}

func TestMutantsNoExtraBind(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-extra-bind")
}

func TestProduct_LintMutantNoExtraBind(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-extra-bind")
}

func TestMutantsNoUnusedLabels(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-unused-labels")
}

func TestProduct_LintMutantNoUnusedLabels(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-unused-labels")
}

func TestMutantsNoUselessRename(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "no-useless-rename")
}

func TestProduct_LintMutantNoUselessRename(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "no-useless-rename")
}

func TestMutantsDefaultParamLast(test *testing.T) {
	test.Parallel()
	mutantRuleShard(test, "default-param-last")
}

func TestProduct_LintMutantDefaultParamLast(test *testing.T) {
	test.Parallel()
	requireMutantRuleProduct(test, "default-param-last")
}
