/*
 * The driver's function (main.ts says what the driver is): its blocks, the table that finds them by id,
 * its identifiers, parameters and return place, and what the passes write onto it.
 */

import { panic } from 'adamic';
import { OracleBlock } from './oracle_block.ts';
import type { OraclePlaceInterface } from './oracle_instruction.ts';
import type { BlockIdType, DeclarationIdType, IdentifierIdType } from './static_single_assignment.ts';

export interface OracleIdentifierInterface {
    readonly declaration: DeclarationIdType;
    readonly name: string;
}

export class OracleFunction {
    readonly name: string;
    entry: BlockIdType = 0;
    bound = 0;
    blocks: readonly OracleBlock[] = [];
    readonly table = new Map<BlockIdType, OracleBlock>();
    readonly identifiers: OracleIdentifierInterface[] = [];
    readonly params: OraclePlaceInterface[] = [];
    returns: OraclePlaceInterface | undefined = undefined;
    readonly contextual = new Map<DeclarationIdType, boolean>();

    constructor(name: string) {
        this.name = name;
    }

    identifierAt(id: IdentifierIdType): OracleIdentifierInterface {
        return this.identifiers[id] ?? panic(`no identifier ${id} in ${this.name}`);
    }

    setBlocks(blocks: readonly OracleBlock[]): void {
        this.blocks = blocks;
    }

    // retain forgets every block whose id keep declines, so the table no longer finds it.
    retain(keep: (id: BlockIdType) => boolean): void {
        for(const id of [...this.table.keys()]) {
            if(!keep(id)) {
                this.table.delete(id);
            }
        }
    }

    // placeholderFor is the empty unreachable block the adapter's placeholder puts in place of one, which
    // the table then finds under its id.
    placeholderFor(block: OracleBlock): OracleBlock {
        const placeholder = new OracleBlock(block.id, true);
        placeholder.predecessors = [...block.predecessors];
        this.table.set(block.id, placeholder);
        return placeholder;
    }

    setReturns(place: OraclePlaceInterface): void {
        this.returns = place;
    }

    // mint makes a new identifier of the original's binding and returns its id.
    mint(original: IdentifierIdType): IdentifierIdType {
        const id = this.identifiers.length;
        this.identifiers.push(this.identifierAt(original));
        return id;
    }
}
