/*
 * phi_components.go: Algorithm 5's working state over one function's phis, each named by its index in
 * phis, which is the block array's order and each block's phi order, so the same function always gives
 * the same components in the same order. eliminate.ts says what the step is for.
 *
 * Where the port differs from the Go: the Go answers a phi's index and whether an operand names one as a
 * pair, and here it's the index or undefined. The Go makes its working arrays after checking that some
 * phi has another phi as an operand; here the constructor makes them, and the check comes after.
 * Tarjan's search recurses as the Go's does.
 */

import { panic } from 'adamic';
import type { GraphInterface, IdentifierIdType, PhiInterface } from './static_single_assignment.ts';

// PhiComponents is Algorithm 5's working state over one function's phis (Go's phiComponents).
export class PhiComponents<F, B, P> {
    private readonly graph: GraphInterface<F, B, P>;
    private readonly phis: readonly PhiInterface<P>[];
    // index maps a phi's result to its index in phis.
    private readonly index = new Map<IdentifierIdType, number>();
    // rewrites maps the result of each phi in a collapsed component to the value it collapsed to, and
    // resolve reads an identifier through it, so an operand from a collapsed component reads as its value.
    private readonly rewrites: Map<IdentifierIdType, IdentifierIdType>;
    private readonly resolve: (id: IdentifierIdType) => IdentifierIdType;

    // member[i] is the number of the search phi i last joined: a search covers the phis handed to
    // removeRedundant, and an edge to a phi outside them is not followed. Searches are numbered from 1,
    // so a phi no search has covered is in none.
    private readonly member: number[];
    private search = 0;
    // order, lowest, onStack and stack are Tarjan's: when the search first reached each phi, the earliest
    // phi on the stack it reaches back to, and the phis whose component is still open.
    private readonly order: number[];
    private readonly lowest: number[];
    private readonly onStack: boolean[];
    private readonly stack: number[] = [];
    private visited = 0;
    // component[i] is the number of the component phi i was last placed in, numbered from 1 across every
    // search, so a phi is in a component exactly when the numbers match.
    private readonly component: number[];
    private components = 0;
    // found is the current search's components, in the order Tarjan's algorithm closes them: a component
    // closes after every component its phis use, which is the order Algorithm 5 wants.
    private found: number[][] = [];

    constructor(
        graph: GraphInterface<F, B, P>,
        phis: readonly PhiInterface<P>[],
        rewrites: Map<IdentifierIdType, IdentifierIdType>,
        resolve: (id: IdentifierIdType) => IdentifierIdType,
    ) {
        this.graph = graph;
        this.phis = phis;
        this.rewrites = rewrites;
        this.resolve = resolve;
        let position = 0;
        for(const phi of phis) {
            this.index.set(graph.identifierOf(phi.place), position);
            position++;
        }
        this.member = Array.from({ length: phis.length }, () => 0);
        this.order = Array.from({ length: phis.length }, () => 0);
        this.lowest = Array.from({ length: phis.length }, () => 0);
        this.onStack = Array.from({ length: phis.length }, () => false);
        this.component = Array.from({ length: phis.length }, () => 0);
    }

    // anyPhiOperand reports whether some phi has another phi as an operand, without which no component
    // has two phis and the step has nothing to do.
    anyPhiOperand(): boolean {
        for(const phi of this.phis) {
            const result = this.graph.identifierOf(phi.place);
            for(const operand of phi.operands) {
                const id = this.graph.identifierOf(operand.place);
                if(this.index.has(id) && id !== result) {
                    return true;
                }
            }
        }
        return false;
    }

    // operand is the index of the phi an operand names, after the components collapsed so far, or
    // undefined when it names none.
    private operand(place: P): number | undefined {
        return this.index.get(this.resolve(this.graph.identifierOf(place)));
    }

    // removeRedundant is Algorithm 5's removeRedundantPhis over the phis at these indices: their strongly
    // connected components, each processed once every component it uses has been.
    removeRedundant(phis: readonly number[]): void {
        this.search++;
        for(const index of phis) {
            this.member[index] = this.search;
            this.order[index] = -1;
        }
        this.found = [];
        for(const index of phis) {
            if(this.order[index] === -1) {
                this.connect(index);
            }
        }
        // Processing may recurse into another search, which replaces found, so this search keeps its own.
        const found = this.found;
        for(const component of found) {
            this.process(component);
        }
    }

    // connect is Tarjan's strongly connected components from a phi, over the phis in the current search.
    private connect(phi: number): void {
        this.order[phi] = this.visited;
        this.lowest[phi] = this.visited;
        this.visited++;
        this.stack.push(phi);
        this.onStack[phi] = true;

        const operands = (this.phis[phi] ?? panic('a phi index past its end')).operands;
        for(const entry of operands) {
            const next = this.operand(entry.place);
            if(next === undefined || this.member[next] !== this.search) {
                continue;
            }
            if(this.order[next] === -1) {
                this.connect(next);
                this.lowest[phi] = Math.min(
                    this.lowest[phi] ?? panic('a phi index past its end'),
                    this.lowest[next] ?? panic('a phi index past its end'),
                );
            }
            else if(this.onStack[next] === true) {
                this.lowest[phi] = Math.min(
                    this.lowest[phi] ?? panic('a phi index past its end'),
                    this.order[next] ?? panic('a phi index past its end'),
                );
            }
        }

        if(this.lowest[phi] !== this.order[phi]) {
            return;
        }
        this.components++;
        const component: number[] = [];
        for(;;) {
            const top = this.stack.pop() ?? panic('an empty component stack');
            this.onStack[top] = false;
            this.component[top] = this.components;
            component.push(top);
            if(top === phi) {
                break;
            }
        }
        // Tarjan's algorithm pops a component in reverse; this puts it back in phis' order.
        component.sort((left, right) => left - right);
        this.found.push(component);
    }

    // process is Algorithm 5's processSCC: a component with one value from outside collapses to it, and
    // one with several recurses on its inner phis.
    private process(component: readonly number[]): void {
        if(component.length < 2) {
            return;
        }
        const componentNumber = this.component[component[0] ?? panic('an empty component')];
        const inner: number[] = [];
        // outside is the first value from outside the component, and outsideValues counts the distinct
        // ones up to two, since one is the only count that collapses.
        let outside: IdentifierIdType = 0;
        let outsideValues = 0;
        for(const phi of component) {
            let isInner = true;
            const operands = (this.phis[phi] ?? panic('a phi index past its end')).operands;
            for(const entry of operands) {
                const next = this.operand(entry.place);
                if(next !== undefined && this.component[next] === componentNumber) {
                    continue;
                }
                isInner = false;
                const value = this.resolve(this.graph.identifierOf(entry.place));
                if(outsideValues === 0) {
                    outside = value;
                    outsideValues = 1;
                }
                else if(value !== outside) {
                    outsideValues = 2;
                }
            }
            if(isInner) {
                inner.push(phi);
            }
        }
        if(outsideValues === 1) {
            for(const phi of component) {
                const place = (this.phis[phi] ?? panic('a phi index past its end')).place;
                this.rewrites.set(this.graph.identifierOf(place), outside);
            }
        }
        else if(outsideValues > 1 && inner.length > 1) {
            this.removeRedundant(inner);
        }
    }
}
