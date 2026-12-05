import type { RuleContext } from '../../context.ts';
import type { ParseNode } from '../../../../typescript/parser/nodes.ts';
import { messageBannedWrapperObjectType } from './messages.ts';

export class Rule {
    readonly context: RuleContext;
    constructor(context: RuleContext) {
        this.context = context;
    }
    // A wrapper is fixed to its primitive, except in an implements clause, where only an object type fits.
    visit(node: ParseNode, index: number): void {
        // Go's rule returns no listeners without a type checker (no_wrapper_object_types.go), and stage 1 has
        // none, so the rule reports nothing here (`GAPS.md`, gap 6). Below is what Go does with a checker, except its
        // shadow test: Go asks scope.IsGlobalName whether the name is the global wrapper, which needs the
        // checker and is not ported yet: it has to be ported before this branch is ever taken.
        if(!this.context.hasTypeChecker) {
            return;
        }
        const name = node.children[0] ?? -1;
        if(name < 0 || this.context.node(name).kind !== 'Identifier') {
            return;
        }
        const text = this.context.node(name).text;
        if(!['BigInt', 'Boolean', 'Number', 'Object', 'String', 'Symbol'].includes(text)) {
            return;
        }
        let parent = this.context.parent(index);
        let implementsHeritage = false;
        for(let depth = 0; depth < 2 && parent >= 0; depth++) {
            if(
                this.context.node(parent).kind === 'HeritageClause' &&
                this.context.node(parent).operator === 'ImplementsKeyword'
            ) {
                implementsHeritage = true;
            }
            parent = this.context.parent(parent);
        }
        this.context.report(
            name,
            '@typescript-eslint/no-wrapper-object-types',
            'bannedWrapperObjectType',
            messageBannedWrapperObjectType,
            implementsHeritage ? '' : 'fix',
            implementsHeritage ? '' : text.toLowerCase(),
            '',
        );
    }
}

export function create(context: RuleContext): Rule {
    return new Rule(context);
}
