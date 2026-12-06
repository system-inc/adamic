// optionschema.Validate's supported schema vocabulary. No unrecognized constraint passes silently.
import { panic } from 'adamic';
import { OptionsJson } from './options_json.ts';
export class OptionSchema {
    readonly schema: OptionsJson;
    readonly root: number;
    unsupported = '';
    readonly initialUnsupported: string = '';
    constructor(text: string) {
        this.schema = new OptionsJson(text);
        this.root = this.schema.parse();
        if(this.root < 0) {
            this.unsupported = 'invalid schema JSON';
        }
        else {
            this.audit(this.root);
        }
        this.initialUnsupported = this.unsupported;
    }
    audit(index: number): void {
        const schemaNode = this.schema.node(index);
        if(schemaNode.kind === 'boolean') {
            return;
        }
        if(schemaNode.kind !== 'object') {
            this.unsupported = 'schema must be an object or boolean';
            return;
        }
        const known = [
            'type',
            'enum',
            'const',
            'minimum',
            'maximum',
            'minLength',
            'maxLength',
            'minItems',
            'maxItems',
            'uniqueItems',
            'required',
            'properties',
            'additionalProperties',
            'items',
            'additionalItems',
            'allOf',
            'anyOf',
            'oneOf',
            'not',
            '$ref',
            '$defs',
            'definitions',
            'description',
            'default',
            'title',
            'deprecated',
        ];
        for(let keyIndex = 0; keyIndex < schemaNode.keys.length; keyIndex++) {
            const key = schemaNode.keys[keyIndex] ?? panic('schema key');
            const child = schemaNode.children[keyIndex] ?? panic('schema child');
            if(key === '$ref' && this.reference(this.schema.node(child).text) < 0) {
                return;
            }
            if(!known.includes(key)) {
                this.unsupported = `unsupported schema keyword ${key}`;
                return;
            }
            if(['properties', '$defs', 'definitions'].includes(key)) {
                for(const member of this.schema.node(child).children) {
                    this.audit(member);
                }
            }
            else if(
                ['allOf', 'anyOf', 'oneOf'].includes(key) ||
                (key === 'items' && this.schema.node(child).kind === 'array')
            ) {
                for(const member of this.schema.node(child).children) {
                    this.audit(member);
                }
            }
            else if(['items', 'additionalItems', 'additionalProperties', 'not'].includes(key)) {
                this.audit(child);
            }
            if(this.unsupported !== '') {
                return;
            }
        }
    }
    field(index: number, name: string): number {
        return this.schema.field(index, name);
    }
    limit(index: number, name: string, fallback: number): number {
        const field = this.field(index, name);
        return field < 0 ? fallback : this.schema.node(field).number;
    }
    reference(text: string): number {
        if(!text.startsWith('#/')) {
            this.unsupported = 'external schema reference';
            return -1;
        }
        let target = this.root;
        for(const raw of text.slice(2).split('/')) {
            const key = raw.split('~1').join('/').split('~0').join('~');
            const node = this.schema.node(target);
            target = node.kind === 'array' ? (node.children[Number.parseInt(key, 10)] ?? -1) : this.field(target, key);
            if(target < 0) {
                this.unsupported = 'missing schema reference';
                return -1;
            }
        }
        return target;
    }
    validate(schemaIndex: number, values: OptionsJson, valueIndex: number, depth: number): boolean {
        if(depth > 512) {
            this.unsupported = 'schema recursion exceeds 512';
            return false;
        }
        const schemaNode = this.schema.node(schemaIndex);
        const value = values.node(valueIndex);
        if(schemaNode.kind === 'boolean') {
            return schemaNode.text === 'true';
        }
        const ref = this.field(schemaIndex, '$ref');
        if(ref >= 0) {
            const target = this.reference(this.schema.node(ref).text);
            return target >= 0 && this.validate(target, values, valueIndex, depth + 1);
        }
        const type = this.field(schemaIndex, 'type');
        if(type >= 0) {
            const typeNode = this.schema.node(type);
            const names =
                typeNode.kind === 'array'
                    ? typeNode.children.map((child) => this.schema.node(child).text)
                    : [typeNode.text];
            if(
                !names.some(
                    (name) =>
                        name === value.kind ||
                        (name === 'integer' &&
                            value.kind === 'number' &&
                            Number.isFinite(value.number) &&
                            Number.isInteger(value.number)),
                )
            ) {
                return false;
            }
        }
        const constant = this.field(schemaIndex, 'const');
        if(constant >= 0 && !values.equal(valueIndex, this.schema, constant)) {
            return false;
        }
        const enumeration = this.field(schemaIndex, 'enum');
        if(
            enumeration >= 0 &&
            !this.schema.node(enumeration).children.some((member) => values.equal(valueIndex, this.schema, member))
        ) {
            return false;
        }
        if(
            value.kind === 'number' &&
            (value.number < this.limit(schemaIndex, 'minimum', -Infinity) ||
                value.number > this.limit(schemaIndex, 'maximum', Infinity))
        ) {
            return false;
        }
        if(value.kind === 'string') {
            const characterCount = [...value.text].length;
            if(
                characterCount < this.limit(schemaIndex, 'minLength', 0) ||
                characterCount > this.limit(schemaIndex, 'maxLength', Infinity)
            ) {
                return false;
            }
        }
        if(value.kind === 'array') {
            if(
                value.children.length < this.limit(schemaIndex, 'minItems', 0) ||
                value.children.length > this.limit(schemaIndex, 'maxItems', Infinity)
            ) {
                return false;
            }
            const unique = this.field(schemaIndex, 'uniqueItems');
            if(unique >= 0 && this.schema.node(unique).text === 'true') {
                for(let later = 0; later < value.children.length; later++) {
                    for(let earlier = 0; earlier < later; earlier++) {
                        if(
                            values.equal(
                                value.children[later] ?? panic('item'),
                                values,
                                value.children[earlier] ?? panic('item'),
                            )
                        ) {
                            return false;
                        }
                    }
                }
            }
            const items = this.field(schemaIndex, 'items');
            if(items >= 0) {
                const tuple = this.schema.node(items);
                for(let itemIndex = 0; itemIndex < value.children.length; itemIndex++) {
                    const item =
                        tuple.kind === 'array'
                            ? (tuple.children[itemIndex] ?? this.field(schemaIndex, 'additionalItems'))
                            : items;
                    if(
                        item >= 0 &&
                        !this.validate(item, values, value.children[itemIndex] ?? panic('item'), depth + 1)
                    ) {
                        return false;
                    }
                }
            }
        }
        if(value.kind === 'object') {
            const required = this.field(schemaIndex, 'required');
            if(
                required >= 0 &&
                this.schema
                    .node(required)
                    .children.some((member) => !value.keys.includes(this.schema.node(member).text))
            ) {
                return false;
            }
            const properties = this.field(schemaIndex, 'properties');
            const additional = this.field(schemaIndex, 'additionalProperties');
            for(let keyIndex = 0; keyIndex < value.keys.length; keyIndex++) {
                const name = value.keys[keyIndex] ?? panic('key');
                const declared = properties < 0 ? -1 : this.field(properties, name);
                const constraint = declared >= 0 ? declared : additional;
                if(
                    constraint >= 0 &&
                    !this.validate(constraint, values, value.children[keyIndex] ?? panic('member'), depth + 1)
                ) {
                    return false;
                }
            }
        }
        for(const group of ['allOf', 'anyOf', 'oneOf']) {
            const branches = this.field(schemaIndex, group);
            if(branches < 0) {
                continue;
            }
            let matched = 0;
            const children = this.schema.node(branches).children;
            for(const branch of children) {
                if(this.validate(branch, values, valueIndex, depth + 1)) {
                    matched++;
                }
            }
            if(
                (group === 'allOf' && matched !== children.length) ||
                (group === 'anyOf' && matched === 0) ||
                (group === 'oneOf' && matched !== 1)
            ) {
                return false;
            }
        }
        const not = this.field(schemaIndex, 'not');
        return not < 0 || !this.validate(not, values, valueIndex, depth + 1);
    }
    check(options: string): string {
        this.unsupported = this.initialUnsupported;
        if(this.unsupported.length > 0) {
            return `NotYet: ${this.unsupported}`;
        }
        const values = new OptionsJson(options);
        const root = values.parse();
        if(root < 0 || values.node(root).kind !== 'array') {
            return 'invalid';
        }
        const valid = this.validate(this.root, values, root, 0);
        return this.unsupported !== '' ? `NotYet: ${this.unsupported}` : valid ? 'valid' : 'invalid';
    }
}
