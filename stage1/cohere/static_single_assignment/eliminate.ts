/*
 * eliminate.go: redundant phi elimination.
 *
 * A phi is redundant when it is not actually a merge: every operand is the same value, or every operand
 * is either the same value or the phi's own result. The second case is what a loop produces when the
 * body does not reassign the variable (the back edge feeds the phi its own output), and it is the reason
 * this cannot be a simple "are all operands equal" test.
 *
 * Braun's construction places a phi whenever a lookup crosses a join, before it knows whether the
 * operands will agree. On a loop it must: the header's phi is minted before the back edge's value
 * exists. So construction cannot avoid producing redundant phis, and a redundant phi is not cosmetic:
 * it is a value that appears to have several reaching definitions when it has one, which is precisely
 * the fact every pass above this will key on.
 *
 * Removal cascades: deleting one phi can make another redundant, since a phi's operand may be the
 * removed phi's result. So this iterates to a fixed point rather than making one pass. Upstream's
 * equivalent is `eliminate_redundant_phi.rs`, 177 lines.
 *
 * A cycle of phis the one-at-a-time rule can't see: irreducible control flow, a loop entered at two
 * blocks as Go's `goto` can make, gives each entry block a phi whose operands are the value from before
 * the loop and the other entry's phi. Each phi sees two distinct operands, so neither is trivial, yet
 * together they only ever hold the one value from outside. Braun et al. (CC 2013, section 3.2) name
 * this a redundant set: phis that reference only each other and one other value. Their Lemma 1 shows
 * every redundant set holds a strongly connected component that is redundant on its own, so their
 * Algorithm 5 looks there:
 *
 *  1. Take the graph of the phis, with an edge from each phi to each operand that is a phi.
 *  2. Visit its strongly connected components with the components a phi uses before the phi's own, so
 *     an operand from outside the current component has already been collapsed if it could be.
 *  3. A component of one phi was the trivial rule's to judge, and is left. For a larger one, gather the
 *     operands from outside it. One value means every phi in the component is that value. More than one
 *     means each phi with an outside operand is a real merge, and the phis whose operands all lie
 *     inside (the inner phis) may still hold a redundant component of their own, so the step recurses
 *     on them. None means nothing reaches the component, and it is left.
 *
 * The trivial rule then runs again, since a collapsed component can leave a phi trivial, and the two
 * alternate until neither removes anything. JavaScript and TypeScript have no `goto`, so their flow is
 * reducible and this step should find nothing there; it is here for Go and for Adamic. phi_components.ts
 * holds its working state.
 */

import { PhiComponents } from './phi_components.ts';
import type { GraphInterface, IdentifierIdType, PhiInterface, PlaceVisitorType } from './static_single_assignment.ts';

/*
 * redundantPhiValue is the single value a phi collapses to, or undefined when it does not collapse.
 *
 * The rule, which is upstream's: ignoring operands that are the phi's own result, if every remaining
 * operand names one value, the phi is that value. A phi with no operands other than itself cannot arise
 * from a reachable block and is treated as not redundant so it stays visible.
 */
function redundantPhiValue<F, B, P>(
    graph: GraphInterface<F, B, P>,
    phi: PhiInterface<P>,
): IdentifierIdType | undefined {
    const result = graph.identifierOf(phi.place);
    let candidate: IdentifierIdType | undefined;
    for(const entry of phi.operands) {
        const operand = graph.identifierOf(entry.place);
        if(operand === result) {
            continue;
        }
        if(candidate === undefined) {
            candidate = operand;
            continue;
        }
        if(operand !== candidate) {
            return undefined;
        }
    }
    return candidate;
}

// applyRewrites rewrites every place in the function through resolve.
function applyRewrites<F, B, P>(
    graph: GraphInterface<F, B, P>,
    fn: F,
    resolve: (id: IdentifierIdType) => IdentifierIdType,
): void {
    // It takes the role it ignores: written (place) => ..., its type could be seen as Graph's
    // withIdentifier, and since it captures graph, stage 0's cycle finder would see the graph holding it
    // (`GAPS.md`, "The cycle rule's cost").
    // eslint-disable-next-line @typescript-eslint/no-unused-vars -- the parameter is what keeps the visitor from being seen as withIdentifier
    const rewrite: PlaceVisitorType<P> = (place, _role) =>
        graph.withIdentifier(place, resolve(graph.identifierOf(place)));
    for(const block of graph.blocks(fn)) {
        for(const phi of graph.phis(block)) {
            phi.place = rewrite(phi.place, 'Define');
            for(const operand of phi.operands) {
                operand.place = rewrite(operand.place, 'Use');
            }
        }
        const count = graph.instructionCount(fn, block);
        for(let index = 0; index < count; index++) {
            graph.eachInstructionPlace(fn, block, index, rewrite);
        }
        graph.eachTerminalPlace(block, rewrite);
    }
    const params = graph.params(fn);
    for(let index = 0; index < params.length; index++) {
        const param = params[index];
        if(param !== undefined) {
            params[index] = rewrite(param, 'Define');
        }
    }
    const returns = graph.returns(fn);
    if(returns !== undefined) {
        graph.setReturns(fn, rewrite(returns, 'Use'));
    }
}

/*
 * rewriteChain resolves an identifier through rewrites to the end of its chain.
 *
 * A removed phi may collapse to another removed phi's result, so each chain is chased to its end before
 * rewriting. The chain is acyclic because a phi only collapses to a value that is not itself, and a
 * component only to a value outside it.
 */
function rewriteChain(rewrites: Map<IdentifierIdType, IdentifierIdType>): (id: IdentifierIdType) => IdentifierIdType {
    return function(start: IdentifierIdType): IdentifierIdType {
        let id = start;
        let seen = 0;
        for(;;) {
            const next = rewrites.get(id);
            if(next === undefined) {
                return id;
            }
            id = next;
            seen++;
            if(seen > rewrites.size) {
                // Defensive: a cycle cannot arise from the redundancy tests, but a caller that hand-built
                // phis could create one, and looping forever is the worst possible response.
                return id;
            }
        }
    };
}

// eliminateTrivialPhis removes every phi the trivial rule finds redundant in one pass over the function,
// rewrites the references to them, and reports whether it removed any.
function eliminateTrivialPhis<F, B, P>(graph: GraphInterface<F, B, P>, fn: F): boolean {
    // rewrites maps a removed phi's result to what it collapsed to.
    const rewrites = new Map<IdentifierIdType, IdentifierIdType>();

    for(const block of graph.blocks(fn)) {
        const kept: PhiInterface<P>[] = [];
        for(const phi of graph.phis(block)) {
            const collapsed = redundantPhiValue(graph, phi);
            if(collapsed !== undefined) {
                rewrites.set(graph.identifierOf(phi.place), collapsed);
                continue;
            }
            kept.push(phi);
        }
        graph.setPhis(block, kept);
    }

    if(rewrites.size === 0) {
        return false;
    }
    applyRewrites(graph, fn, rewriteChain(rewrites));
    return true;
}

// eliminateRedundantComponents is Braun et al.'s Algorithm 5 over the function's phis, once: it removes
// every strongly connected component of phis that holds only one value from outside it, rewrites the
// references to them, and reports whether it removed any. The file comment says why.
function eliminateRedundantComponents<F, B, P>(graph: GraphInterface<F, B, P>, fn: F): boolean {
    // A component this step can collapse has two phis at least, each reaching the other. Most functions
    // have fewer, and this runs for every one, so they are counted before anything is gathered.
    let count = 0;
    for(const block of graph.blocks(fn)) {
        count += graph.phis(block).length;
    }
    if(count < 2) {
        return false;
    }
    const phis: PhiInterface<P>[] = [];
    for(const block of graph.blocks(fn)) {
        for(const phi of graph.phis(block)) {
            phis.push(phi);
        }
    }
    const rewrites = new Map<IdentifierIdType, IdentifierIdType>();
    const resolve = rewriteChain(rewrites);
    const components = new PhiComponents(graph, phis, rewrites, resolve);
    if(!components.anyPhiOperand()) {
        return false;
    }

    const every: number[] = [];
    for(let index = 0; index < count; index++) {
        every.push(index);
    }
    components.removeRedundant(every);
    if(rewrites.size === 0) {
        return false;
    }

    for(const block of graph.blocks(fn)) {
        const kept: PhiInterface<P>[] = [];
        for(const phi of graph.phis(block)) {
            if(!rewrites.has(graph.identifierOf(phi.place))) {
                kept.push(phi);
            }
        }
        graph.setPhis(block, kept);
    }
    applyRewrites(graph, fn, resolve);
    return true;
}

/*
 * eliminateRedundantPhis removes phis that are not merges, rewriting every reference to a removed phi's
 * result to the value it collapsed to.
 *
 * Runs to a fixed point over one function; an IR recurses into nested functions itself. The trivial rule
 * runs to its own fixed point first, then the strongly connected step, and the two alternate until
 * neither removes a phi. The phis kept stay in their blocks in the order they were in.
 */
export function eliminateRedundantPhis<F, B, P>(graph: GraphInterface<F, B, P>, fn: F): void {
    for(;;) {
        while(eliminateTrivialPhis(graph, fn)) {
            // Each pass can leave another phi trivial, so it runs until one removes nothing.
        }
        if(!eliminateRedundantComponents(graph, fn)) {
            return;
        }
    }
}
