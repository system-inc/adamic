/*
 * The driver's instruction (main.ts says what the driver is): the places it uses and defines, whether it
 * is a context store, and the evaluation order the finalizer gives it.
 */

import type { EvaluationOrderType, IdentifierIdType, PlaceVisitorType, RoleType } from './static_single_assignment.ts';

export interface OraclePlaceInterface {
    readonly id: IdentifierIdType;
    readonly tag: string;
}

// visitAll visits every place in places, in order, and returns what each visit returned, in order.
export function visitAll(
    places: readonly OraclePlaceInterface[],
    role: RoleType,
    visit: PlaceVisitorType<OraclePlaceInterface>,
): OraclePlaceInterface[] {
    const visited: OraclePlaceInterface[] = [];
    for(const place of places) {
        visited.push(visit(place, role));
    }
    return visited;
}

export class OracleInstruction {
    uses: OraclePlaceInterface[] = [];
    defines: OraclePlaceInterface[] = [];
    contextStore = false;
    // result is the definition a context store's own result is, the one the verifier counts.
    readonly result: IdentifierIdType;
    order: EvaluationOrderType = 0;

    constructor(result: IdentifierIdType) {
        this.result = result;
    }

    // visitPlaces visits its uses, then its defines, and keeps what each visit returns.
    visitPlaces(visit: PlaceVisitorType<OraclePlaceInterface>): void {
        this.uses = visitAll(this.uses, 'Use', visit);
        this.defines = visitAll(this.defines, 'Define', visit);
    }
}
