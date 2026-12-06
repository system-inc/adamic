/*
 * The driver's block (main.ts says what the driver is): its instructions, the edges its terminal names,
 * and what the passes write onto it.
 */

import { type OracleInstruction, type OraclePlaceInterface, visitAll } from './oracle_instruction.ts';
import type {
    BlockIdType,
    EdgeType,
    EvaluationOrderType,
    PhiInterface,
    PlaceVisitorType,
} from './static_single_assignment.ts';

export interface OracleEdgeInterface {
    readonly to: BlockIdType;
    readonly kind: EdgeType;
}

export class OracleBlock {
    readonly id: BlockIdType;
    readonly instructions: OracleInstruction[] = [];
    readonly edges: OracleEdgeInterface[] = [];
    returns = false;
    predecessors: readonly BlockIdType[] = [];
    phis: readonly PhiInterface<OraclePlaceInterface>[] = [];
    terminalUses: OraclePlaceInterface[] = [];
    terminalDefines: OraclePlaceInterface[] = [];
    terminalOrder: EvaluationOrderType = 0;
    readonly placeholder: boolean;

    constructor(id: BlockIdType, placeholder: boolean) {
        this.id = id;
        this.placeholder = placeholder;
    }

    setPredecessors(predecessors: readonly BlockIdType[]): void {
        this.predecessors = predecessors;
    }

    setPhis(phis: readonly PhiInterface<OraclePlaceInterface>[]): void {
        this.phis = phis;
    }

    setTerminalOrder(order: EvaluationOrderType): void {
        this.terminalOrder = order;
    }

    // visitTerminalPlaces visits its terminal's uses, then its defines, and keeps what each visit returns.
    visitTerminalPlaces(visit: PlaceVisitorType<OraclePlaceInterface>): void {
        this.terminalUses = visitAll(this.terminalUses, 'Use', visit);
        this.terminalDefines = visitAll(this.terminalDefines, 'Define', visit);
    }
}
