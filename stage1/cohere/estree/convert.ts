import { ordinaryBinary } from './binaryConvert.ts';
import { modifierKinds } from './sourceGrammar.ts';
import { accessibility, dataChildren, emptyIdentifier } from './modifiers.ts';
import { typeList } from './typeLists.ts';
import { convertJsx } from './jsxConvert.ts';
import { keywordTypes, unaryTypes } from './simpleTypes.ts';
import { validTemplate } from './templateValidation.ts';
import { literalFields, literalKinds } from './literal.ts';
// Conversion reads indexed TypeScript nodes. Unrepresented syntax fails before output.
import { panic } from 'adamic:process/Panic';
import type { Parser } from './sourceParser.ts';
import { Scanner } from '../../typescript/scanner/scanner.ts';
import { keywords, punctuators } from '../../typescript/scanner/tokens.ts';
import type { ParseNode } from '../../typescript/parser/nodes.ts';
import { Arena } from './arena.ts';
import type { Value } from './values.ts';
import { absent, boolValue, childValue, listValue, stringValue, templateValue } from './values.ts';
import { byteUnit, unitOffsets } from './strippedText.ts';

export class Converter {
    readonly parser: Parser;
    readonly arena = new Arena();
    readonly text: string;
    readonly offsets: readonly number[];
    readonly scanner: Scanner;
    readonly parents: number[] = [];
    readonly typeCastEnds: number[] = [];
    babel = false;
    readonly spellings = new Map<string, string>();
    constructor(parser: Parser, text: string) {
        this.parser = parser;
        this.text = text;
        this.offsets = unitOffsets(text);
        this.scanner = new Scanner(text);
        for(let remaining = parser.nodes.length; remaining > 0; remaining--) {
            this.parents.push(-1);
        }
        for(let index = 0; index < parser.nodes.length; index++) {
            for(const child of this.ts(index).children) {
                this.parents[child] = index;
            }
        }
        for(const [spelling, kind] of keywords) {
            this.spellings.set(kind, spelling);
        }
        for(const [spelling, kind] of punctuators) {
            this.spellings.set(kind, spelling);
        }
    }
    ts(id: number): ParseNode {
        return this.parser.node(id);
    }
    kind(id: number): string {
        return id < 0 ? '' : this.ts(id).kind;
    }
    child(id: number, index: number): number {
        return this.ts(id).children[index] ?? -1;
    }
    startUnit(id: number): number {
        const node = this.ts(id);
        this.scanner.pos = node.pos;
        this.scanner.scan();
        return this.scanner.start;
    }
    byte(unit: number): number {
        return this.offsets[unit] ?? panic('AST range outside source');
    }
    start(id: number): number {
        return this.byte(this.startUnit(id));
    }
    raw(id: number): string {
        return this.text.slice(this.startUnit(id), this.ts(id).end);
    }
    create(id: number, type: string): number {
        return this.arena.newNode(type, this.start(id), this.byte(this.ts(id).end));
    }
    set(id: number, key: string, value: Value): void {
        this.arena.node(id).set(key, value);
    }
    converted(id: number, pattern = false, parent = -1): Value {
        return childValue(this.convert(id, pattern, parent));
    }
    list(ids: readonly number[], pattern = false, parent = -1): Value {
        const result: number[] = [];
        for(const id of ids) {
            result.push(this.convert(id, pattern, parent));
        }
        return listValue(result);
    }
    identifier(id: number): number {
        if(this.ts(id).text === '') {
            return panic('ESTree parser recovery produced an empty identifier');
        }
        this.startUnit(id);
        if(this.scanner.kind !== 'Identifier' && !this.scanner.kind.endsWith('Keyword')) {
            return panic('ESTree parser recovered an identifier from a different token');
        }
        const result = this.create(id, 'Identifier');
        this.set(result, 'decorators', listValue([]));
        this.set(result, 'name', stringValue(this.ts(id).text));
        this.set(result, 'optional', boolValue(false));
        this.set(result, 'typeAnnotation', absent());
        return result;
    }
    patternFields(id: number): void {
        this.set(id, 'decorators', listValue([]));
        this.set(id, 'optional', boolValue(false));
        this.set(id, 'typeAnnotation', absent());
    }
    annotation(id: number): number {
        const result = this.arena.newNode(
            'TSTypeAnnotation',
            this.byte(this.ts(id).pos - 1),
            this.byte(this.ts(id).end),
        );
        this.set(result, 'typeAnnotation', this.converted(id));
        return result;
    }
    bind(id: number, type: number): number {
        const result = this.convert(id);
        if(type >= 0) {
            const annotation = this.annotation(type);
            this.set(result, 'typeAnnotation', childValue(annotation));
            this.arena.node(result).end = Math.max(this.arena.node(result).end, this.arena.node(annotation).end);
        }
        return result;
    }
    property(id: number, pattern: boolean): number {
        const node = this.ts(id);
        const children = dataChildren(this.parser.nodes, id);
        const name = children[0] ?? -1;
        const shorthand = node.kind === 'ShorthandPropertyAssignment';
        const result = this.create(id, 'Property');
        this.set(result, 'computed', boolValue(this.kind(name) === 'ComputedPropertyName'));
        this.set(result, 'key', this.converted(name));
        this.set(result, 'kind', stringValue('init'));
        this.set(result, 'method', boolValue(false));
        this.set(result, 'optional', boolValue(false));
        this.set(result, 'shorthand', boolValue(shorthand));
        const initialized = node.children.some((child) => this.kind(child) === 'EqualsToken');
        let value = this.convert(shorthand ? name : (children[children.length - 1] ?? -1), pattern, id);
        if(shorthand && initialized) {
            const initializer = children[children.length - 1] ?? -1;
            const assignment = this.create(id, 'AssignmentPattern');
            this.set(assignment, 'decorators', listValue([]));
            this.set(assignment, 'left', this.converted(name, true));
            this.set(assignment, 'optional', boolValue(false));
            this.set(assignment, 'right', this.converted(initializer));
            this.set(assignment, 'typeAnnotation', absent());
            value = assignment;
        }
        this.set(result, 'value', childValue(value));
        return result;
    }
    body(ids: readonly number[], parent: number, directives: boolean): Value {
        const result: number[] = [];
        let allowed = directives;
        for(const id of ids) {
            if(this.kind(id) === 'EndOfFile') {
                continue;
            }
            const child = this.convert(id, false, parent);
            if(child < 0) {
                continue;
            }
            const expression = this.arena.node(child).child('expression');
            if(allowed && this.kind(id) === 'ExpressionStatement' && this.kind(this.child(id, 0)) === 'StringLiteral') {
                const raw = this.arena.node(expression).string('raw');
                this.set(child, 'directive', stringValue(raw.slice(1, -1)));
            }
            else {
                allowed = false;
            }
            result.push(child);
        }
        return listValue(result);
    }
    chain(result: number, source: number): number {
        const node = this.arena.node(result);
        const key =
            node.type === 'CallExpression' ? 'callee' : node.type === 'MemberExpression' ? 'object' : 'expression';
        const child = node.child(key);
        let chain = false;
        if(
            this.arena.type(child) === 'ChainExpression' &&
            this.kind(this.child(source, 0)) !== 'ParenthesizedExpression'
        ) {
            this.set(result, key, this.arena.node(child).get('expression'));
            chain = true;
        }
        if(!node.bool('optional') && !chain) {
            return result;
        }
        const wrapper = this.arena.newNode('ChainExpression', node.start, node.end);
        this.set(wrapper, 'expression', childValue(result));
        return wrapper;
    }
    hasModifier(id: number, kind: string): boolean {
        for(const child of this.ts(id).children) {
            if(this.kind(child) === kind) {
                return true;
            }
            if(
                !this.kind(child).endsWith('Keyword') &&
                this.kind(child) !== 'Decorator' &&
                this.kind(child) !== 'AsteriskToken'
            ) {
                break;
            }
        }
        return false;
    }
    exports(id: number, result: number): number {
        const children: number[] = [];
        for(const child of this.ts(id).children) {
            if(this.kind(child) !== 'Decorator') {
                children.push(child);
            }
        }
        const exported = children[0] ?? -1;
        if(this.kind(exported) !== 'ExportKeyword') {
            return result;
        }
        const next = children[1] ?? -1;
        const defaulted = this.kind(next) === 'DefaultKeyword';
        this.scanner.pos = this.ts(defaulted ? next : exported).end;
        this.scanner.scan();
        this.arena.node(result).start = this.byte(this.scanner.start);
        const wrapper = this.create(id, defaulted ? 'ExportDefaultDeclaration' : 'ExportNamedDeclaration');
        this.arena.node(wrapper).start = this.start(exported);
        if(defaulted) {
            this.set(wrapper, 'declaration', childValue(result));
            this.set(wrapper, 'exportKind', stringValue('value'));
        }
        else {
            this.set(wrapper, 'attributes', listValue([]));
            this.set(wrapper, 'declaration', childValue(result));
            this.set(
                wrapper,
                'exportKind',
                stringValue(
                    ['TSInterfaceDeclaration', 'TSTypeAliasDeclaration'].includes(this.arena.type(result)) ||
                        this.arena.node(result).bool('declare')
                        ? 'type'
                        : 'value',
                ),
            );
            this.set(wrapper, 'source', absent());
            this.set(wrapper, 'specifiers', listValue([]));
        }
        return wrapper;
    }
    isTypeParameter(id: number): boolean {
        return ['TypeParameter', 'EmptyTypeParameters'].includes(this.kind(id));
    }
    wrapper(ids: readonly number[], parameters: boolean): number {
        return typeList(this.arena, this.text, this.offsets, this.parser.nodes, ids, parameters, (id) =>
            this.convert(id),
        );
    }
    parameters(ids: readonly number[]): Value {
        const result: number[] = [];
        for(const id of ids) {
            const converted = this.convert(id);
            const decorators: number[] = [];
            for(const child of this.ts(id).children) {
                if(this.kind(child) === 'Decorator') {
                    decorators.push(this.convert(child));
                }
            }
            this.set(converted, 'decorators', listValue(decorators));
            result.push(converted);
        }
        return listValue(result);
    }
    separated(left: number, right: number, token: string): boolean {
        if(left < 0 || right < 0) {
            return false;
        }
        this.scanner.pos = this.ts(left).end;
        this.scanner.scan();
        return this.scanner.kind === token && this.scanner.start < this.startUnit(right);
    }
    parameter(id: number, parent: number): number {
        const children = dataChildren(this.parser.nodes, id);
        let index = 0;
        const rest = this.kind(children[index] ?? -1) === 'DotDotDotToken';
        if(rest) {
            index++;
        }
        const name = children[index] ?? panic('missing parameter name');
        index++;
        const question = this.kind(children[index] ?? -1) === 'QuestionToken';
        if(question) {
            index++;
        }
        let type = -1;
        if(this.separated(question ? (children[index - 1] ?? -1) : name, children[index] ?? -1, 'ColonToken')) {
            type = children[index] ?? -1;
            index++;
        }
        const initializer = children[index] ?? -1;
        let parameter = this.convert(name, false, parent);
        let result = parameter;
        if(rest) {
            parameter = this.create(id, 'RestElement');
            this.set(parameter, 'argument', this.converted(name));
            this.patternFields(parameter);
            this.set(parameter, 'value', absent());
            result = parameter;
        }
        else if(initializer >= 0) {
            result = this.arena.newNode('AssignmentPattern', this.start(name), this.byte(this.ts(initializer).end));
            this.set(result, 'decorators', listValue([]));
            this.set(result, 'left', childValue(parameter));
            this.set(result, 'optional', boolValue(false));
            this.set(result, 'right', this.converted(initializer));
            this.set(result, 'typeAnnotation', absent());
        }
        if(type >= 0) {
            const annotation = this.annotation(type);
            this.set(parameter, 'typeAnnotation', childValue(annotation));
            this.arena.node(parameter).end = Math.max(this.arena.node(parameter).end, this.arena.node(annotation).end);
        }
        if(question) {
            this.arena.node(parameter).end = Math.max(
                this.arena.node(parameter).end,
                this.byte(this.ts(children[index - (type >= 0 ? 2 : 1)] ?? -1).end),
            );
            this.set(parameter, 'optional', boolValue(true));
        }
        let hasModifiers = false;
        for(const child of this.ts(id).children) {
            if(this.kind(child) === 'Decorator') {
                continue;
            }
            hasModifiers = this.kind(child).endsWith('Keyword');
            break;
        }
        if(hasModifiers) {
            const wrapper = this.create(id, 'TSParameterProperty');
            this.set(wrapper, 'accessibility', accessibility(this.parser.nodes, id));
            this.set(wrapper, 'decorators', listValue([]));
            this.set(wrapper, 'override', boolValue(this.hasModifier(id, 'OverrideKeyword')));
            this.set(wrapper, 'parameter', childValue(result));
            this.set(wrapper, 'readonly', boolValue(this.hasModifier(id, 'ReadonlyKeyword')));
            this.set(wrapper, 'static', boolValue(this.hasModifier(id, 'StaticKeyword')));
            return wrapper;
        }
        return result;
    }
    functionNode(id: number): number {
        const children = dataChildren(this.parser.nodes, id);
        const arrow = this.kind(id) === 'ArrowFunction';
        let index = 0;
        let name = -1;
        if(!arrow && this.kind(children[index] ?? -1) === 'Identifier') {
            name = children[index] ?? -1;
            index++;
        }
        const types: number[] = [];
        while(this.isTypeParameter(children[index] ?? -1)) {
            types.push(children[index] ?? -1);
            index++;
        }
        const params: number[] = [];
        while(this.kind(children[index] ?? -1) === 'Parameter') {
            params.push(children[index] ?? -1);
            index++;
        }
        let returnType = -1;
        if(
            index < children.length &&
            this.kind(children[index] ?? -1) !== 'Block' &&
            this.kind(children[index] ?? -1) !== 'EqualsGreaterThanToken' &&
            (!arrow || this.kind(children[index + 1] ?? -1) === 'EqualsGreaterThanToken')
        ) {
            returnType = children[index] ?? -1;
            index++;
        }
        if(arrow && this.kind(children[index] ?? -1) === 'EqualsGreaterThanToken') {
            index++;
        }
        const body = children[index] ?? -1;
        const result = this.create(
            id,
            arrow
                ? 'ArrowFunctionExpression'
                : this.kind(id) === 'FunctionDeclaration'
                  ? body < 0
                      ? 'TSDeclareFunction'
                      : 'FunctionDeclaration'
                  : 'FunctionExpression',
        );
        this.set(result, 'async', boolValue(this.hasModifier(id, 'AsyncKeyword')));
        this.set(result, 'body', this.converted(body, false, id));
        if(!arrow) {
            this.set(
                result,
                'declare',
                boolValue(this.kind(id) === 'FunctionDeclaration' && this.hasModifier(id, 'DeclareKeyword')),
            );
        }
        this.set(result, 'expression', boolValue(arrow && this.kind(body) !== 'Block'));
        this.set(result, 'generator', boolValue(!arrow && this.hasModifier(id, 'AsteriskToken')));
        this.set(result, 'id', this.converted(name));
        this.set(result, 'params', this.parameters(params));
        this.set(result, 'returnType', childValue(returnType >= 0 ? this.annotation(returnType) : -1));
        this.set(result, 'typeParameters', childValue(this.wrapper(types, true)));
        return this.kind(id) === 'FunctionDeclaration' ? this.exports(id, result) : result;
    }
    bindingElement(id: number, parent: number): number {
        const children = this.ts(id).children;
        if(children.length === 0) {
            return -1;
        }
        let index = 0;
        const rest = this.kind(children[index] ?? -1) === 'DotDotDotToken';
        if(rest) {
            index++;
        }
        let name = children[index] ?? -1;
        index++;
        const key = name;
        let shorthand = true;
        if(this.kind(parent) === 'ObjectBindingPattern' && this.separated(name, children[index] ?? -1, 'ColonToken')) {
            shorthand = false;
            name = children[index] ?? -1;
            index++;
        }
        const initializer = children[index] ?? -1;
        if(this.kind(parent) === 'ArrayBindingPattern') {
            const item = this.convert(name);
            if(initializer >= 0) {
                const result = this.create(id, 'AssignmentPattern');
                this.set(result, 'decorators', listValue([]));
                this.set(result, 'left', childValue(item));
                this.set(result, 'optional', boolValue(false));
                this.set(result, 'right', this.converted(initializer));
                this.set(result, 'typeAnnotation', absent());
                return result;
            }
            if(rest) {
                const result = this.create(id, 'RestElement');
                this.set(result, 'argument', childValue(item));
                this.patternFields(result);
                this.set(result, 'value', absent());
                return result;
            }
            return item;
        }
        const result = this.create(id, rest ? 'RestElement' : 'Property');
        if(rest) {
            this.set(result, 'argument', this.converted(key));
            this.patternFields(result);
            this.set(result, 'value', absent());
        }
        else {
            this.set(result, 'computed', boolValue(!shorthand && this.kind(key) === 'ComputedPropertyName'));
            this.set(result, 'key', this.converted(key));
            this.set(result, 'kind', stringValue('init'));
            this.set(result, 'method', boolValue(false));
            this.set(result, 'optional', boolValue(false));
            this.set(result, 'shorthand', boolValue(shorthand));
            this.set(result, 'value', this.converted(name));
        }
        if(initializer >= 0) {
            const assignment = this.arena.newNode(
                'AssignmentPattern',
                this.start(name),
                this.byte(this.ts(initializer).end),
            );
            this.set(assignment, 'decorators', listValue([]));
            this.set(assignment, 'left', this.converted(name));
            this.set(assignment, 'optional', boolValue(false));
            this.set(assignment, 'right', this.converted(initializer));
            this.set(assignment, 'typeAnnotation', absent());
            this.set(result, 'value', childValue(assignment));
        }
        return result;
    }
    bodyStart(id: number, after: number): number {
        this.scanner.pos = after;
        this.scanner.scan();
        while(this.scanner.kind !== 'OpenBraceToken') {
            if(this.scanner.pos >= this.ts(id).end) {
                return panic('unrepresented body start');
            }
            this.scanner.scan();
        }
        return this.byte(this.scanner.start);
    }
    entityExpression(id: number): number {
        if(this.kind(id) !== 'QualifiedName') {
            return this.convert(id);
        }
        const result = this.create(id, 'MemberExpression');
        this.set(result, 'computed', boolValue(false));
        this.set(result, 'object', childValue(this.entityExpression(this.child(id, 0))));
        this.set(result, 'optional', boolValue(false));
        this.set(result, 'property', this.converted(this.child(id, 1)));
        return result;
    }
    heritage(id: number, interface_: boolean): number {
        const result = this.create(id, interface_ ? 'TSInterfaceHeritage' : 'TSClassImplements');
        let expression = this.child(id, 0);
        if(expression < 0 && this.kind(id).endsWith('Keyword')) {
            expression = this.create(id, 'Identifier');
            this.set(expression, 'decorators', listValue([]));
            this.set(expression, 'name', stringValue(this.spellings.get(this.kind(id)) ?? this.raw(id)));
            this.set(expression, 'optional', boolValue(false));
            this.set(expression, 'typeAnnotation', absent());
        }
        else {
            expression = this.entityExpression(expression);
        }
        this.set(result, 'expression', childValue(expression));
        this.set(result, 'typeArguments', childValue(this.wrapper(this.ts(id).children.slice(1), false)));
        return result;
    }
    classNode(id: number, interface_: boolean): number {
        const children = dataChildren(this.parser.nodes, id);
        let index = 0;
        let name = -1;
        if(this.kind(children[index] ?? -1) === 'Identifier') {
            name = children[index] ?? -1;
            index++;
        }
        const types: number[] = [];
        while(this.isTypeParameter(children[index] ?? -1)) {
            types.push(children[index] ?? -1);
            index++;
        }
        const extendsTypes: number[] = [];
        const implementsTypes: number[] = [];
        let after = index > 0 ? this.ts(children[index - 1] ?? -1).end : this.ts(id).pos;
        let extendsSeen = false;
        let implementsSeen = false;
        while(this.kind(children[index] ?? -1) === 'HeritageClause') {
            const clause = this.ts(children[index] ?? -1);
            const keep = interface_ || (clause.operator === 'ExtendsKeyword' ? !extendsSeen : !implementsSeen);
            for(const type of clause.children) {
                if(!keep) {
                    continue;
                }
                if(clause.operator === 'ExtendsKeyword') {
                    extendsTypes.push(type);
                }
                else {
                    implementsTypes.push(type);
                }
            }
            if(clause.operator === 'ExtendsKeyword') {
                extendsSeen = true;
            }
            if(clause.operator === 'ImplementsKeyword') {
                implementsSeen = true;
            }
            after = clause.end;
            index++;
        }
        const members: number[] = [];
        for(const child of children.slice(index)) {
            if(this.kind(child) !== 'SemicolonClassElement') {
                members.push(child);
            }
        }
        const body = this.arena.newNode(
            interface_ ? 'TSInterfaceBody' : 'ClassBody',
            this.bodyStart(id, after),
            this.byte(this.ts(id).end),
        );
        this.set(body, 'body', this.list(members, false, id));
        const result = this.create(
            id,
            interface_
                ? 'TSInterfaceDeclaration'
                : this.kind(id) === 'ClassDeclaration'
                  ? 'ClassDeclaration'
                  : 'ClassExpression',
        );
        if(!interface_) {
            this.set(result, 'abstract', boolValue(this.hasModifier(id, 'AbstractKeyword')));
        }
        this.set(result, 'body', childValue(body));
        this.set(result, 'declare', boolValue(this.hasModifier(id, 'DeclareKeyword')));
        const decorators: number[] = [];
        if(!interface_) {
            for(const child of this.ts(id).children) {
                if(this.kind(child) === 'Decorator') {
                    decorators.push(this.convert(child));
                }
            }
            this.set(result, 'decorators', listValue(decorators));
        }
        const convertedHeritage: number[] = [];
        for(const type of interface_ ? extendsTypes : implementsTypes) {
            convertedHeritage.push(this.heritage(type, interface_));
        }
        if(interface_) {
            this.set(result, 'extends', listValue(convertedHeritage));
        }
        this.set(result, 'id', this.converted(name));
        if(!interface_) {
            this.set(result, 'implements', listValue(convertedHeritage));
            const first = extendsTypes[0] ?? -1;
            this.set(result, 'superClass', first >= 0 ? this.converted(this.child(first, 0)) : absent());
            this.set(
                result,
                'superTypeArguments',
                childValue(first >= 0 ? this.wrapper(this.ts(first).children.slice(1), false) : -1),
            );
        }
        this.set(result, 'typeParameters', childValue(this.wrapper(types, true)));
        return this.exports(id, result);
    }
    member(id: number, parent: number): number {
        const children = dataChildren(this.parser.nodes, id);
        let index = 0;
        const constructor = this.kind(id) === 'Constructor';
        const signature =
            ['MethodSignature', 'PropertySignature', 'IndexSignature'].includes(this.kind(id)) ||
            ((this.kind(id) === 'GetAccessor' || this.kind(id) === 'SetAccessor') &&
                ['InterfaceDeclaration', 'TypeLiteral'].includes(this.kind(parent)));
        const name = constructor || this.kind(id) === 'IndexSignature' ? -1 : (children[index] ?? -1);
        if(name >= 0) {
            index++;
        }
        const marker = ['QuestionToken', 'ExclamationToken'].includes(this.kind(children[index] ?? -1))
            ? (children[index] ?? -1)
            : -1;
        if(marker >= 0) {
            index++;
        }
        const types: number[] = [];
        while(this.isTypeParameter(children[index] ?? -1)) {
            types.push(children[index] ?? -1);
            index++;
        }
        const params: number[] = [];
        while(this.kind(children[index] ?? -1) === 'Parameter') {
            params.push(children[index] ?? -1);
            index++;
        }
        let type = -1;
        const next = children[index] ?? -1;
        const previous = index > 0 ? (children[index - 1] ?? -1) : -1;
        if(
            next >= 0 &&
            this.kind(next) !== 'Block' &&
            ((this.kind(id) !== 'PropertyDeclaration' && this.kind(id) !== 'PropertySignature') ||
                this.separated(previous, next, 'ColonToken'))
        ) {
            type = next;
            index++;
        }
        const initializer = children[index] ?? -1;
        const property = this.kind(id) === 'PropertyDeclaration' || this.kind(id) === 'PropertySignature';
        if(property) {
            const abstract = this.hasModifier(id, 'AbstractKeyword');
            const accessor = this.hasModifier(id, 'AccessorKeyword');
            const result = this.create(
                id,
                signature
                    ? 'TSPropertySignature'
                    : accessor
                      ? abstract
                          ? 'TSAbstractAccessorProperty'
                          : 'AccessorProperty'
                      : abstract
                        ? 'TSAbstractPropertyDefinition'
                        : 'PropertyDefinition',
            );
            this.set(result, 'accessibility', accessibility(this.parser.nodes, id));
            this.set(result, 'computed', boolValue(this.kind(name) === 'ComputedPropertyName'));
            if(!signature) {
                this.set(result, 'declare', boolValue(this.hasModifier(id, 'DeclareKeyword')));
                const decorators: number[] = [];
                for(const child of this.ts(id).children) {
                    if(this.kind(child) === 'Decorator') {
                        decorators.push(this.convert(child));
                    }
                }
                this.set(result, 'decorators', listValue(decorators));
                this.set(result, 'definite', boolValue(this.kind(marker) === 'ExclamationToken'));
            }
            this.set(result, 'key', this.converted(name));
            this.set(result, 'optional', boolValue(this.kind(marker) === 'QuestionToken'));
            if(!signature) {
                this.set(result, 'override', boolValue(this.hasModifier(id, 'OverrideKeyword')));
            }
            this.set(result, 'readonly', boolValue(this.hasModifier(id, 'ReadonlyKeyword')));
            this.set(result, 'static', boolValue(this.hasModifier(id, 'StaticKeyword')));
            this.set(result, 'typeAnnotation', childValue(type >= 0 ? this.annotation(type) : -1));
            if(!signature) {
                this.set(result, 'value', abstract ? absent() : this.converted(initializer));
            }
            return result;
        }
        if(this.kind(id) === 'IndexSignature') {
            const result = this.create(id, 'TSIndexSignature');
            this.set(result, 'accessibility', accessibility(this.parser.nodes, id));
            this.set(result, 'parameters', this.list(params));
            this.set(result, 'readonly', boolValue(this.hasModifier(id, 'ReadonlyKeyword')));
            this.set(result, 'static', boolValue(this.hasModifier(id, 'StaticKeyword')));
            this.set(result, 'typeAnnotation', childValue(type >= 0 ? this.annotation(type) : -1));
            return result;
        }
        const kind = this.kind(id) === 'GetAccessor' ? 'get' : this.kind(id) === 'SetAccessor' ? 'set' : 'method';
        if(signature) {
            const result = this.create(id, 'TSMethodSignature');
            this.set(result, 'accessibility', accessibility(this.parser.nodes, id));
            this.set(result, 'computed', boolValue(this.kind(name) === 'ComputedPropertyName'));
            this.set(result, 'key', this.converted(name));
            this.set(result, 'kind', stringValue(kind));
            this.set(result, 'optional', boolValue(this.kind(marker) === 'QuestionToken'));
            this.set(result, 'params', this.parameters(params));
            this.set(result, 'readonly', boolValue(this.hasModifier(id, 'ReadonlyKeyword')));
            this.set(result, 'returnType', childValue(type >= 0 ? this.annotation(type) : -1));
            this.set(result, 'static', boolValue(this.hasModifier(id, 'StaticKeyword')));
            this.set(result, 'typeParameters', childValue(this.wrapper(types, true)));
            return result;
        }
        let scanStart = name >= 0 ? this.ts(name).end : this.ts(id).pos;
        if(constructor) {
            for(const child of this.ts(id).children) {
                if(modifierKinds.includes(this.kind(child))) {
                    scanStart = this.ts(child).end;
                }
                else {
                    break;
                }
            }
        }
        this.scanner.pos = scanStart;
        this.scanner.scan();
        const constructorStart = this.scanner.start;
        const constructorEnd = this.scanner.pos;
        const constructorKind = this.scanner.kind;
        while(this.scanner.kind !== 'OpenParenToken') {
            if(this.scanner.pos >= this.ts(id).end) {
                return panic('unrepresented method parameter start');
            }
            this.scanner.scan();
        }
        const functionStart = this.byte(this.scanner.start);
        const typeParameters = this.wrapper(types, true);
        const method = this.arena.newNode(
            initializer < 0 ? 'TSEmptyBodyFunctionExpression' : 'FunctionExpression',
            typeParameters >= 0 ? Math.min(functionStart, this.arena.node(typeParameters).start) : functionStart,
            this.byte(this.ts(id).end),
        );
        this.set(method, 'async', boolValue(!constructor && this.hasModifier(id, 'AsyncKeyword')));
        this.set(method, 'body', this.converted(initializer, false, id));
        this.set(method, 'declare', boolValue(false));
        this.set(method, 'expression', boolValue(false));
        this.set(method, 'generator', boolValue(!constructor && this.hasModifier(id, 'AsteriskToken')));
        this.set(method, 'id', absent());
        this.set(
            method,
            'params',
            this.kind(parent) === 'ObjectLiteralExpression' ? this.list(params) : this.parameters(params),
        );
        this.set(method, 'returnType', childValue(type >= 0 ? this.annotation(type) : -1));
        this.set(method, 'typeParameters', childValue(typeParameters));
        let key = this.convert(name);
        if(constructor) {
            key = this.arena.newNode(
                constructorKind === 'StringLiteral' ? 'Literal' : 'Identifier',
                this.byte(constructorStart),
                this.byte(constructorEnd),
            );
            if(constructorKind === 'StringLiteral') {
                this.set(key, 'raw', stringValue(this.text.slice(constructorStart, constructorEnd)));
                this.set(key, 'value', stringValue('constructor'));
            }
            else {
                this.set(key, 'decorators', listValue([]));
                this.set(key, 'name', stringValue('constructor'));
                this.set(key, 'optional', boolValue(false));
                this.set(key, 'typeAnnotation', absent());
            }
        }
        const object = this.kind(parent) === 'ObjectLiteralExpression';
        const result = this.create(
            id,
            object
                ? 'Property'
                : this.hasModifier(id, 'AbstractKeyword')
                  ? 'TSAbstractMethodDefinition'
                  : 'MethodDefinition',
        );
        if(!object) {
            this.set(result, 'accessibility', accessibility(this.parser.nodes, id));
        }
        this.set(result, 'computed', boolValue(!constructor && this.kind(name) === 'ComputedPropertyName'));
        if(!object) {
            const decorators: number[] = [];
            if(!constructor) {
                for(const child of this.ts(id).children) {
                    if(this.kind(child) === 'Decorator') {
                        decorators.push(this.convert(child));
                    }
                }
            }
            this.set(result, 'decorators', listValue(decorators));
        }
        this.set(result, 'key', childValue(key));
        this.set(
            result,
            'kind',
            stringValue(
                constructor
                    ? this.hasModifier(id, 'StaticKeyword')
                        ? 'method'
                        : 'constructor'
                    : !object &&
                        !this.hasModifier(id, 'StaticKeyword') &&
                        this.kind(name) === 'StringLiteral' &&
                        this.ts(name).text === 'constructor'
                      ? 'constructor'
                      : object && this.kind(id) === 'MethodDeclaration'
                        ? 'init'
                        : kind,
            ),
        );
        if(object) {
            this.set(result, 'method', boolValue(this.kind(id) === 'MethodDeclaration'));
        }
        this.set(result, 'optional', boolValue(!constructor && this.kind(marker) === 'QuestionToken'));
        if(object) {
            this.set(result, 'shorthand', boolValue(false));
        }
        else {
            this.set(result, 'override', boolValue(!constructor && this.hasModifier(id, 'OverrideKeyword')));
            this.set(result, 'static', boolValue(this.hasModifier(id, 'StaticKeyword')));
        }
        this.set(result, 'value', childValue(method));
        return result;
    }
    importDeclaration(id: number): number {
        const children = dataChildren(this.parser.nodes, id);
        const clause = this.kind(children[0] ?? -1) === 'ImportClause' ? (children[0] ?? -1) : -1;
        const source = children[clause >= 0 ? 1 : 0] ?? -1;
        const attributes = children[clause >= 0 ? 2 : 1] ?? -1;
        const specifiers: number[] = [];
        if(clause >= 0) {
            for(const child of this.ts(clause).children) {
                if(this.kind(child) === 'Identifier') {
                    const local = this.convert(child);
                    const result = this.arena.newNode(
                        'ImportDefaultSpecifier',
                        this.arena.node(local).start,
                        this.arena.node(local).end,
                    );
                    this.set(result, 'local', childValue(local));
                    specifiers.push(result);
                }
                else if(this.kind(child) === 'NamespaceImport') {
                    specifiers.push(this.convert(child));
                }
                else if(this.kind(child) === 'NamedImports') {
                    for(const specifier of this.ts(child).children) {
                        specifiers.push(this.convert(specifier));
                    }
                }
                else {
                    return panic('unrepresented import clause');
                }
            }
        }
        const result = this.create(id, 'ImportDeclaration');
        this.set(result, 'attributes', attributes >= 0 ? this.list(this.ts(attributes).children) : listValue([]));
        this.set(
            result,
            'importKind',
            stringValue(clause >= 0 && this.ts(clause).semantic === 'TypeKeyword' ? 'type' : 'value'),
        );
        this.set(
            result,
            'phase',
            clause >= 0 && this.ts(clause).semantic === 'DeferKeyword' ? stringValue('defer') : absent(),
        );
        this.set(result, 'source', this.converted(source));
        this.set(result, 'specifiers', listValue(specifiers));
        return result;
    }
    exportDeclaration(id: number): number {
        const children = dataChildren(this.parser.nodes, id);
        const named = this.kind(children[0] ?? -1) === 'NamedExports';
        const namespace = this.kind(children[0] ?? -1) === 'NamespaceExport';
        const source = children[named || namespace ? 1 : 0] ?? -1;
        const attributes = children[named || namespace ? 2 : 1] ?? -1;
        const result = this.create(id, named ? 'ExportNamedDeclaration' : 'ExportAllDeclaration');
        this.set(result, 'attributes', attributes >= 0 ? this.list(this.ts(attributes).children) : listValue([]));
        if(named) {
            this.set(result, 'declaration', absent());
        }
        else {
            this.set(result, 'exported', namespace ? this.converted(this.child(children[0] ?? -1, 0)) : absent());
        }
        this.set(result, 'exportKind', stringValue(this.ts(id).semantic === '1' ? 'type' : 'value'));
        this.set(result, 'source', this.converted(source));
        if(named) {
            this.set(result, 'specifiers', this.list(this.ts(children[0] ?? -1).children));
        }
        return result;
    }
    moduleNode(id: number): number {
        const children = dataChildren(this.parser.nodes, id);
        const name = children[0] ?? -1;
        const global = this.ts(id).operator === 'GlobalKeyword';
        let innermost = id;
        let declared = this.hasModifier(id, 'DeclareKeyword');
        let body = children[children.length - 1] ?? -1;
        if(body === name) {
            body = -1;
        }
        let convertedName = this.convert(name);
        if(!global && this.kind(name) !== 'StringLiteral') {
            while(this.kind(body) === 'ModuleDeclaration') {
                innermost = body;
                if(this.hasModifier(innermost, 'DeclareKeyword')) {
                    declared = true;
                }
                const parts = dataChildren(this.parser.nodes, innermost);
                const right = this.convert(parts[0] ?? -1);
                const qualified = this.arena.newNode(
                    'TSQualifiedName',
                    this.arena.node(convertedName).start,
                    this.arena.node(right).end,
                );
                this.set(qualified, 'left', childValue(convertedName));
                this.set(qualified, 'right', childValue(right));
                convertedName = qualified;
                body = parts[parts.length - 1] ?? -1;
                if(body === (parts[0] ?? -1)) {
                    body = -1;
                }
            }
        }
        const result = this.create(id, 'TSModuleDeclaration');
        if(global) {
            this.set(result, 'body', this.converted(body));
            this.set(result, 'declare', boolValue(declared));
            this.set(result, 'global', boolValue(true));
            this.set(result, 'id', childValue(convertedName));
            this.set(result, 'kind', stringValue('global'));
        }
        else if(this.kind(name) === 'StringLiteral') {
            this.set(result, 'kind', stringValue('module'));
            if(body >= 0) {
                this.set(result, 'body', this.converted(body));
            }
            this.set(result, 'declare', boolValue(declared));
            this.set(result, 'global', boolValue(false));
            this.set(result, 'id', childValue(convertedName));
        }
        else {
            this.set(result, 'body', this.converted(body));
            this.set(result, 'declare', boolValue(declared));
            this.set(result, 'global', boolValue(false));
            this.set(result, 'id', childValue(convertedName));
            this.set(
                result,
                'kind',
                stringValue(this.ts(innermost).operator === 'NamespaceKeyword' ? 'namespace' : 'module'),
            );
        }
        return this.exports(id, result);
    }
    mapped(id: number): number {
        const children = this.ts(id).children;
        let index = 0;
        let readonly: Value = absent();
        if(['ReadonlyKeyword', 'PlusToken', 'MinusToken'].includes(this.kind(children[index] ?? -1))) {
            readonly =
                this.kind(children[index] ?? -1) === 'ReadonlyKeyword'
                    ? boolValue(true)
                    : stringValue(this.spellings.get(this.kind(children[index] ?? -1)) ?? '');
            index++;
        }
        const parameter = children[index] ?? -1;
        index++;
        let name = -1;
        this.scanner.pos = this.ts(parameter).end;
        this.scanner.scan();
        if(this.scanner.kind === 'AsKeyword') {
            name = children[index] ?? -1;
            index++;
        }
        let optional: Value = boolValue(false);
        if(['QuestionToken', 'PlusToken', 'MinusToken'].includes(this.kind(children[index] ?? -1))) {
            optional =
                this.kind(children[index] ?? -1) === 'QuestionToken'
                    ? boolValue(true)
                    : stringValue(this.spellings.get(this.kind(children[index] ?? -1)) ?? '');
            index++;
        }
        const result = this.create(id, 'TSMappedType');
        this.set(result, 'constraint', this.converted(this.child(parameter, 1)));
        this.set(result, 'key', this.converted(this.child(parameter, 0)));
        this.set(result, 'nameType', this.converted(name));
        this.set(result, 'optional', optional);
        this.set(result, 'readonly', readonly);
        this.set(
            result,
            'typeAnnotation',
            this.converted(this.kind(children[index] ?? -1) === 'MappedMembers' ? -1 : (children[index] ?? -1)),
        );
        return result;
    }
    forNode(id: number): number {
        const children = this.ts(id).children;
        const fields = [-1, -1, -1];
        let slot = 0;
        const scan = new Scanner(this.text);
        scan.pos = this.ts(id).pos;
        scan.scan();
        scan.scan();
        scan.scan();
        for(const child of children.slice(0, -1)) {
            const start = this.startUnit(child);
            while(scan.start < start) {
                if(scan.kind === 'SemicolonToken') {
                    slot++;
                }
                scan.scan();
            }
            if(slot >= 3) {
                return panic('unrepresented for header');
            }
            fields[slot] = child;
            scan.pos = this.ts(child).end;
            scan.scan();
        }
        const result = this.create(id, 'ForStatement');
        this.set(result, 'body', this.converted(children[children.length - 1] ?? -1));
        this.set(result, 'init', this.converted(fields[0] ?? -1));
        this.set(result, 'test', this.converted(fields[1] ?? -1));
        this.set(result, 'update', this.converted(fields[2] ?? -1));
        return result;
    }
    unit(byte: number): number {
        return byteUnit(this.offsets, byte);
    }
    importType(id: number): number {
        const children = this.ts(id).children;
        const argument = children[0] ?? -1;
        let index = 1;
        const attributes = this.kind(children[index] ?? -1) === 'ImportAttributes' ? (children[index] ?? -1) : -1;
        if(attributes >= 0) {
            index++;
        }
        const qualifier = ['Identifier', 'QualifiedName'].includes(this.kind(children[index] ?? -1))
            ? (children[index] ?? -1)
            : -1;
        if(qualifier >= 0) {
            index++;
        }
        let options = -1;
        if(attributes >= 0) {
            const properties: number[] = [];
            for(const attribute of this.ts(attributes).children) {
                const property = this.create(attribute, 'Property');
                this.set(property, 'computed', boolValue(false));
                this.set(property, 'key', this.converted(this.child(attribute, 0)));
                this.set(property, 'kind', stringValue('init'));
                this.set(property, 'method', boolValue(false));
                this.set(property, 'optional', boolValue(false));
                this.set(property, 'shorthand', boolValue(false));
                this.set(property, 'value', this.converted(this.child(attribute, 1)));
                properties.push(property);
            }
            const value = this.create(attributes, 'ObjectExpression');
            this.set(value, 'properties', listValue(properties));
            this.scanner.pos = this.ts(argument).end;
            this.scanner.scan();
            this.scanner.scan();
            const open = this.scanner.start;
            this.scanner.scan();
            const keyStart = this.scanner.start;
            const keyEnd = this.scanner.pos;
            const keyName = this.scanner.kind === 'AssertKeyword' ? 'assert' : 'with';
            this.scanner.pos = this.ts(attributes).end;
            this.scanner.scan();
            if(this.scanner.kind === 'CommaToken') {
                this.scanner.scan();
            }
            const close = this.scanner.pos;
            const key = this.arena.newNode('Identifier', this.byte(keyStart), this.byte(keyEnd));
            this.set(key, 'decorators', listValue([]));
            this.set(key, 'name', stringValue(keyName));
            this.set(key, 'optional', boolValue(false));
            this.set(key, 'typeAnnotation', absent());
            const property = this.arena.newNode('Property', this.byte(keyStart), this.byte(this.ts(attributes).end));
            this.set(property, 'computed', boolValue(false));
            this.set(property, 'key', childValue(key));
            this.set(property, 'kind', stringValue('init'));
            this.set(property, 'method', boolValue(false));
            this.set(property, 'optional', boolValue(false));
            this.set(property, 'shorthand', boolValue(false));
            this.set(property, 'value', childValue(value));
            options = this.arena.newNode('ObjectExpression', this.byte(open), this.byte(close));
            this.set(options, 'properties', listValue([property]));
        }
        const result = this.create(id, 'TSImportType');
        if(this.ts(id).operator === 'TypeOfKeyword') {
            this.scanner.pos = this.ts(id).pos;
            this.scanner.scan();
            this.scanner.scan();
            this.arena.node(result).start = this.byte(this.scanner.start);
        }
        this.set(result, 'options', childValue(options));
        this.set(result, 'qualifier', this.converted(qualifier));
        const convertedArgument = this.convert(argument);
        this.set(result, 'source', this.arena.node(convertedArgument).get('literal'));
        this.set(result, 'typeArguments', childValue(this.wrapper(children.slice(index), false)));
        if(this.ts(id).operator === 'TypeOfKeyword') {
            const query = this.create(id, 'TSTypeQuery');
            this.set(query, 'exprName', childValue(result));
            this.set(query, 'typeArguments', absent());
            return query;
        }
        return result;
    }
    convert(id: number, pattern = false, parentInput = -1): number {
        let parent = parentInput;
        if(id < 0) {
            return -1;
        }
        if(parent < 0) {
            parent = this.parents[id] ?? -1;
        }
        const node = this.ts(id);
        if(node.kind === 'EmptyTypeArguments' || node.kind === 'EmptyTypeParameters') {
            return this.wrapper([id], node.kind === 'EmptyTypeParameters');
        }
        if(node.kind.startsWith('Jsx')) {
            return convertJsx(this.arena, this.parser.nodes, this.offsets, id, (child) => this.convert(child));
        }
        const first = this.child(id, 0);
        const second = this.child(id, 1);
        const third = this.child(id, 2);
        if(node.kind === 'SourceFile') {
            const result = this.create(id, 'Program');
            this.set(result, 'body', this.body(node.children, id, true));
            this.set(result, 'comments', absent());
            this.set(result, 'sourceType', stringValue('module'));
            this.set(result, 'tokens', absent());
            return result;
        }
        if(node.kind === 'Block' || node.kind === 'ModuleBlock') {
            const result = this.create(id, node.kind === 'Block' ? 'BlockStatement' : 'TSModuleBlock');
            const directives =
                node.kind === 'ModuleBlock' ||
                [
                    'FunctionDeclaration',
                    'FunctionExpression',
                    'ArrowFunction',
                    'MethodDeclaration',
                    'GetAccessor',
                    'SetAccessor',
                    'Constructor',
                ].includes(this.kind(parent));
            this.set(result, 'body', this.body(node.children, id, directives));
            return result;
        }
        if(node.kind === 'Identifier') {
            if(node.text === 'this') {
                let current = id;
                let ancestor = this.parents[current] ?? -1;
                while(this.kind(ancestor) === 'QualifiedName' && this.child(ancestor, 0) === current) {
                    current = ancestor;
                    ancestor = this.parents[current] ?? -1;
                }
                if(this.kind(ancestor) === 'TypeQuery') {
                    return this.create(id, 'ThisExpression');
                }
            }
            return this.identifier(id);
        }
        if(node.kind === 'PrivateIdentifier') {
            const result = this.create(id, 'PrivateIdentifier');
            this.set(result, 'name', stringValue(node.text.slice(1)));
            return result;
        }
        if(node.kind === 'OmittedExpression') {
            return -1;
        }
        if(
            node.kind === 'ParenthesizedExpression' ||
            node.kind === 'ParenthesizedType' ||
            node.kind === 'ComputedPropertyName'
        ) {
            if(node.kind === 'ParenthesizedExpression' && this.babel) {
                const start = this.start(id);
                let preceding = -1;
                for(const end of this.typeCastEnds) {
                    if(end <= start) {
                        preceding = end;
                    }
                }
                if(preceding >= 0 && this.text.slice(this.unit(preceding), this.startUnit(id)).trim() === '') {
                    const result = this.create(id, 'ParenthesizedExpression');
                    this.set(result, 'expression', this.converted(first, false, parent));
                    return result;
                }
            }
            return this.convert(first, false, parent);
        }
        if(node.kind === 'ExpressionStatement') {
            const result = this.create(id, 'ExpressionStatement');
            this.set(result, 'directive', absent());
            this.set(result, 'expression', this.converted(first, false, id));
            return result;
        }
        if(node.kind === 'VariableStatement') {
            const children = dataChildren(this.parser.nodes, id);
            const list = children[0] ?? panic('missing variable list');
            const result = this.convert(list);
            this.arena.node(result).start = this.start(id);
            this.arena.node(result).end = this.byte(node.end);
            this.set(result, 'declare', boolValue(this.hasModifier(id, 'DeclareKeyword')));
            return this.exports(id, result);
        }
        if(node.kind === 'VariableDeclarationList') {
            const result = this.create(id, 'VariableDeclaration');
            this.set(result, 'declarations', this.list(node.children, false, id));
            this.set(result, 'declare', boolValue(false));
            this.set(
                result,
                'kind',
                stringValue(
                    node.semantic === '1'
                        ? 'let'
                        : node.semantic === '2'
                          ? 'const'
                          : node.semantic === '4'
                            ? 'using'
                            : node.semantic === '6'
                              ? 'await using'
                              : 'var',
                ),
            );
            return result;
        }
        if(node.kind === 'VariableDeclaration') {
            let index = 1;
            let definite = false;
            if(this.kind(node.children[index] ?? -1) === 'ExclamationToken') {
                definite = true;
                index++;
            }
            let type = -1;

            if(index < node.children.length) {
                const next = node.children[index] ?? -1;
                if(this.separated(definite ? (node.children[1] ?? -1) : first, next, 'ColonToken')) {
                    type = next;
                    index++;
                }
            }
            const init = node.children[index] ?? -1;
            const result = this.create(id, 'VariableDeclarator');
            this.set(result, 'definite', boolValue(definite));
            this.set(result, 'id', childValue(this.bind(first, type)));
            this.set(result, 'init', this.converted(init));
            return result;
        }
        if(node.kind === 'ArrayLiteralExpression' || node.kind === 'ObjectLiteralExpression') {
            const array = node.kind === 'ArrayLiteralExpression';
            const result = this.create(
                id,
                array ? (pattern ? 'ArrayPattern' : 'ArrayExpression') : pattern ? 'ObjectPattern' : 'ObjectExpression',
            );
            if(pattern) {
                this.set(result, 'decorators', listValue([]));
                if(!array) {
                    this.set(result, 'optional', boolValue(false));
                }
            }
            this.set(result, array ? 'elements' : 'properties', this.list(node.children, pattern, id));
            if(pattern) {
                if(array) {
                    this.set(result, 'optional', boolValue(false));
                }
                this.set(result, 'typeAnnotation', absent());
            }
            return result;
        }
        if(node.kind === 'PropertyAssignment' || node.kind === 'ShorthandPropertyAssignment') {
            return this.property(id, pattern);
        }
        if(node.kind === 'SpreadElement' || node.kind === 'SpreadAssignment') {
            const result = this.create(id, pattern ? 'RestElement' : 'SpreadElement');
            this.set(result, 'argument', this.converted(first, pattern));
            if(pattern) {
                this.patternFields(result);
                this.set(result, 'value', absent());
            }
            return result;
        }
        if(node.kind === 'BinaryExpression') {
            const operator = this.raw(second);
            const assignment = [
                '=',
                '+=',
                '-=',
                '*=',
                '**=',
                '/=',
                '%=',
                '<<=',
                '>>=',
                '>>>=',
                '&=',
                '|=',
                '^=',
                '&&=',
                '||=',
                '??=',
            ].includes(operator);
            const logical = ['&&', '||', '??'].includes(operator);
            if(operator === ',') {
                const left = this.convert(first);
                const expressions: number[] = [];
                if(this.arena.type(left) === 'SequenceExpression' && this.kind(first) !== 'ParenthesizedExpression') {
                    for(const expression of this.arena.node(left).list('expressions')) {
                        expressions.push(expression);
                    }
                }
                else {
                    expressions.push(left);
                }
                expressions.push(this.convert(third));
                const result = this.create(id, 'SequenceExpression');
                this.set(result, 'expressions', listValue(expressions));
                return result;
            }
            if(!assignment) {
                return ordinaryBinary(this.arena, this.parser.nodes, this.text, this.offsets, id, (child, owner) =>
                    this.convert(child, false, owner),
                );
            }
            const result = this.create(
                id,
                assignment
                    ? pattern
                        ? 'AssignmentPattern'
                        : 'AssignmentExpression'
                    : logical
                      ? 'LogicalExpression'
                      : 'BinaryExpression',
            );
            if(pattern && assignment) {
                this.set(result, 'decorators', listValue([]));
                this.set(result, 'left', this.converted(first, true, id));
                this.set(result, 'optional', boolValue(false));
                this.set(result, 'right', this.converted(third));
                this.set(result, 'typeAnnotation', absent());
            }
            else {
                this.set(result, 'operator', stringValue(operator));
                this.set(result, 'left', this.converted(first, assignment, id));
                this.set(result, 'right', this.converted(third));
            }
            return result;
        }
        if(node.kind === 'PropertyAccessExpression' || node.kind === 'ElementAccessExpression') {
            const question = this.kind(second) === 'QuestionDotToken';
            const result = this.create(id, 'MemberExpression');
            this.set(result, 'computed', boolValue(node.kind === 'ElementAccessExpression'));
            this.set(result, 'object', this.converted(first));
            this.set(result, 'optional', boolValue(question));
            this.set(result, 'property', this.converted(question ? third : second));
            return this.chain(result, id);
        }
        if(node.kind === 'CallExpression' || node.kind === 'NewExpression') {
            const count = Math.max(0, node.list);
            const args = node.children.slice(node.children.length - count);
            const prefix = node.children.slice(1, node.children.length - count);
            const question = prefix.length > 0 && this.kind(prefix[0] ?? -1) === 'QuestionDotToken';
            const typeArguments = this.wrapper(prefix.slice(question ? 1 : 0), false);
            const result = this.create(id, node.kind);
            if(this.kind(first) === 'ImportKeyword') {
                this.arena.node(result).type = 'ImportExpression';
                this.set(result, 'options', this.converted(args[1] ?? -1));
                this.set(result, 'source', this.converted(args[0] ?? -1));
                return result;
            }
            this.set(result, 'arguments', this.list(args));
            this.set(result, 'callee', this.converted(first));
            if(node.kind === 'CallExpression') {
                this.set(result, 'optional', boolValue(question));
            }
            this.set(result, 'typeArguments', childValue(typeArguments));
            return node.kind === 'CallExpression' ? this.chain(result, id) : result;
        }
        if(
            node.kind === 'PrefixUnaryExpression' ||
            node.kind === 'PostfixUnaryExpression' ||
            node.kind === 'DeleteExpression' ||
            node.kind === 'VoidExpression' ||
            node.kind === 'TypeOfExpression'
        ) {
            const operator =
                node.operator !== ''
                    ? (this.spellings.get(node.operator) ?? panic('missing unary operator'))
                    : node.kind === 'DeleteExpression'
                      ? 'delete'
                      : node.kind === 'VoidExpression'
                        ? 'void'
                        : 'typeof';
            const result = this.create(
                id,
                operator === '++' || operator === '--' ? 'UpdateExpression' : 'UnaryExpression',
            );
            this.set(result, 'argument', this.converted(first));
            this.set(result, 'operator', stringValue(operator));
            this.set(result, 'prefix', boolValue(node.kind !== 'PostfixUnaryExpression'));
            return result;
        }
        if(literalKinds.includes(node.kind)) {
            const result = this.create(id, 'Literal');
            for(const field of literalFields(node, this.raw(id))) {
                this.set(result, field.key, field.value);
            }
            return result;
        }
        if(
            node.kind === 'NoSubstitutionTemplateLiteral' ||
            node.kind === 'TemplateExpression' ||
            node.kind === 'TemplateLiteralType'
        ) {
            const result = this.create(
                id,
                node.kind === 'TemplateLiteralType' ? 'TSTemplateLiteralType' : 'TemplateLiteral',
            );
            const expressions: number[] = [];
            const quasis: number[] = [];
            if(node.kind === 'NoSubstitutionTemplateLiteral') {
                quasis.push(this.template(id, true));
            }
            else {
                quasis.push(this.template(first, false));
                for(const span of node.children.slice(1)) {
                    expressions.push(this.convert(this.child(span, 0)));
                    quasis.push(this.template(this.child(span, 1), this.kind(this.child(span, 1)) === 'TemplateTail'));
                }
            }
            if(node.kind === 'TemplateLiteralType') {
                this.set(result, 'quasis', listValue(quasis));
                this.set(result, 'types', listValue(expressions));
            }
            else {
                this.set(result, 'expressions', listValue(expressions));
                this.set(result, 'quasis', listValue(quasis));
            }
            return result;
        }
        if(node.kind === 'TypeReference') {
            const result = this.create(id, 'TSTypeReference');
            this.set(result, 'typeArguments', childValue(this.wrapper(node.children.slice(1), false)));
            this.set(result, 'typeName', this.converted(first));
            return result;
        }
        if(node.kind === 'ThisKeyword') {
            const result = this.create(id, 'ThisExpression');
            return result;
        }
        if(node.kind === 'SuperKeyword') {
            const result = this.create(id, 'Super');
            return result;
        }
        if(node.kind === 'ThisType') {
            const result = this.create(id, 'TSThisType');
            return result;
        }
        if(node.kind === 'EmptyStatement') {
            const result = this.create(id, 'EmptyStatement');
            return result;
        }
        if(node.kind === 'DebuggerStatement') {
            const result = this.create(id, 'DebuggerStatement');
            return result;
        }
        if(node.kind === 'QualifiedName') {
            const result = this.create(id, 'TSQualifiedName');
            this.set(result, 'left', this.converted(this.child(id, 0), false, id));
            this.set(result, 'right', this.converted(this.child(id, 1), false, id));
            return result;
        }
        if(node.kind === 'ThrowStatement') {
            if(first < 0) {
                return panic('ESTree throw statement requires an expression');
            }
            const result = this.create(id, 'ThrowStatement');
            const argument = this.ts(first);
            this.set(
                result,
                'argument',
                argument.kind === 'Identifier' && argument.text === '' && argument.pos === argument.end
                    ? childValue(emptyIdentifier(this.arena, this.byte(argument.pos)))
                    : this.converted(first, false, id),
            );
            return result;
        }
        if(node.kind === 'IfStatement') {
            const result = this.create(id, 'IfStatement');
            this.set(result, 'alternate', this.converted(this.child(id, 2), false, id));
            this.set(result, 'consequent', this.converted(this.child(id, 1), false, id));
            this.set(result, 'test', this.converted(this.child(id, 0), false, id));
            return result;
        }
        if(node.kind === 'WhileStatement') {
            const result = this.create(id, 'WhileStatement');
            this.set(result, 'body', this.converted(this.child(id, 1), false, id));
            this.set(result, 'test', this.converted(this.child(id, 0), false, id));
            return result;
        }
        if(node.kind === 'DoStatement') {
            const result = this.create(id, 'DoWhileStatement');
            this.set(result, 'body', this.converted(this.child(id, 0), false, id));
            this.set(result, 'test', this.converted(this.child(id, 1), false, id));
            return result;
        }
        if(node.kind === 'WithStatement') {
            const result = this.create(id, 'WithStatement');
            this.set(result, 'body', this.converted(this.child(id, 1), false, id));
            this.set(result, 'object', this.converted(this.child(id, 0), false, id));
            return result;
        }
        if(node.kind === 'LabeledStatement') {
            const result = this.create(id, 'LabeledStatement');
            this.set(result, 'body', this.converted(this.child(id, 1), false, id));
            this.set(result, 'label', this.converted(this.child(id, 0), false, id));
            return result;
        }
        if(node.kind === 'ConditionalExpression') {
            const result = this.create(id, 'ConditionalExpression');
            this.set(result, 'alternate', this.converted(this.child(id, 4), false, id));
            this.set(result, 'consequent', this.converted(this.child(id, 2), false, id));
            this.set(result, 'test', this.converted(this.child(id, 0), false, id));
            return result;
        }
        const keywordType = keywordTypes.get(node.kind);
        if(keywordType !== undefined) {
            return this.create(id, keywordType);
        }
        const unary = unaryTypes.get(node.kind);
        if(unary !== undefined) {
            const result = this.create(id, unary[0] ?? panic('missing unary type'));
            this.set(result, unary[1] ?? panic('missing unary key'), this.converted(first, false, id));
            return result;
        }
        if(node.kind === 'NonNullExpression') {
            const result = this.create(id, 'TSNonNullExpression');
            this.set(result, 'expression', this.converted(this.child(id, 0), false, id));
            return this.chain(result, id);
        }
        if(node.kind === 'IndexedAccessType') {
            const result = this.create(id, 'TSIndexedAccessType');
            this.set(result, 'indexType', this.converted(this.child(id, 1), false, id));
            this.set(result, 'objectType', this.converted(this.child(id, 0), false, id));
            return result;
        }
        if(node.kind === 'ConditionalType') {
            const result = this.create(id, 'TSConditionalType');
            this.set(result, 'checkType', this.converted(this.child(id, 0), false, id));
            this.set(result, 'extendsType', this.converted(this.child(id, 1), false, id));
            this.set(result, 'falseType', this.converted(this.child(id, 3), false, id));
            this.set(result, 'trueType', this.converted(this.child(id, 2), false, id));
            return result;
        }
        if(node.kind === 'AsExpression') {
            const result = this.create(id, 'TSAsExpression');
            this.set(result, 'expression', this.converted(this.child(id, 0), false, id));
            this.set(result, 'typeAnnotation', this.converted(this.child(id, 1), false, id));
            return result;
        }
        if(node.kind === 'SatisfiesExpression') {
            const result = this.create(id, 'TSSatisfiesExpression');
            this.set(result, 'expression', this.converted(this.child(id, 0), false, id));
            this.set(result, 'typeAnnotation', this.converted(this.child(id, 1), false, id));
            return result;
        }
        if(node.kind === 'TypeAssertionExpression') {
            const result = this.create(id, 'TSTypeAssertion');
            this.set(result, 'expression', this.converted(this.child(id, 1), false, id));
            this.set(result, 'typeAnnotation', this.converted(this.child(id, 0), false, id));
            return result;
        }
        if(node.kind === 'ImportAttribute') {
            const result = this.create(id, 'ImportAttribute');
            this.set(result, 'key', this.converted(this.child(id, 0), false, id));
            this.set(result, 'value', this.converted(this.child(id, 1), false, id));
            return result;
        }
        if(node.kind === 'EnumMember') {
            const result = this.create(id, 'TSEnumMember');
            this.set(result, 'id', this.converted(this.child(id, 0), false, id));
            this.set(result, 'initializer', this.converted(this.child(id, 1), false, id));
            return result;
        }
        if(node.kind === 'LiteralType') {
            if(this.kind(first) === 'NullKeyword') {
                return this.create(first, 'TSNullKeyword');
            }
            const result = this.create(id, 'TSLiteralType');
            this.set(result, 'literal', this.converted(first));
            return result;
        }
        if(
            node.kind === 'UnionType' ||
            node.kind === 'IntersectionType' ||
            node.kind === 'TupleType' ||
            node.kind === 'TypeLiteral'
        ) {
            const result = this.create(
                id,
                node.kind === 'UnionType'
                    ? 'TSUnionType'
                    : node.kind === 'IntersectionType'
                      ? 'TSIntersectionType'
                      : node.kind === 'TupleType'
                        ? 'TSTupleType'
                        : 'TSTypeLiteral',
            );
            this.set(
                result,
                node.kind === 'TupleType' ? 'elementTypes' : node.kind === 'TypeLiteral' ? 'members' : 'types',
                this.list(node.children, false, id),
            );
            return result;
        }
        if(node.kind === 'TypeOperator') {
            const result = this.create(id, 'TSTypeOperator');
            this.set(
                result,
                'operator',
                stringValue(this.spellings.get(node.operator) ?? panic('unknown type operator')),
            );
            this.set(result, 'typeAnnotation', this.converted(first));
            return result;
        }
        if(node.kind === 'FunctionDeclaration' || node.kind === 'FunctionExpression' || node.kind === 'ArrowFunction') {
            return this.functionNode(id);
        }
        if(node.kind === 'Parameter') {
            return this.parameter(id, parent);
        }
        if(node.kind === 'BindingElement') {
            return this.bindingElement(id, parent);
        }
        if(node.kind === 'ArrayBindingPattern' || node.kind === 'ObjectBindingPattern') {
            const array = node.kind === 'ArrayBindingPattern';
            const result = this.create(id, array ? 'ArrayPattern' : 'ObjectPattern');
            this.set(result, 'decorators', listValue([]));
            if(!array) {
                this.set(result, 'optional', boolValue(false));
            }
            this.set(result, array ? 'elements' : 'properties', this.list(node.children, true, id));
            if(array) {
                this.set(result, 'optional', boolValue(false));
            }
            this.set(result, 'typeAnnotation', absent());
            return result;
        }
        if(node.kind === 'TypeParameter') {
            const children = dataChildren(this.parser.nodes, id);
            let index = 0;
            while(['InKeyword', 'OutKeyword'].includes(this.kind(children[index] ?? -1))) {
                index++;
            }
            const name = children[index] ?? -1;
            index++;
            let constraint = -1;
            if(this.separated(name, children[index] ?? -1, 'ExtendsKeyword')) {
                constraint = children[index] ?? -1;
                index++;
            }
            const defaultType = children[index] ?? -1;
            const result = this.create(id, 'TSTypeParameter');
            this.set(result, 'const', boolValue(this.hasModifier(id, 'ConstKeyword')));
            this.set(result, 'constraint', this.converted(constraint));
            this.set(result, 'default', this.converted(defaultType));
            this.set(result, 'in', boolValue(this.hasModifier(id, 'InKeyword')));
            this.set(result, 'name', this.converted(name));
            this.set(result, 'out', boolValue(this.hasModifier(id, 'OutKeyword')));
            return result;
        }
        if(node.kind === 'TypeAliasDeclaration') {
            const children = dataChildren(this.parser.nodes, id);
            const types: number[] = [];
            for(const child of children.slice(1, -1)) {
                if(!this.isTypeParameter(child)) {
                    return panic('unexpected type alias child');
                }
                types.push(child);
            }
            const result = this.create(id, 'TSTypeAliasDeclaration');
            this.set(result, 'declare', boolValue(this.hasModifier(id, 'DeclareKeyword')));
            this.set(result, 'id', this.converted(children[0] ?? -1));
            this.set(result, 'typeAnnotation', this.converted(children[children.length - 1] ?? -1));
            this.set(result, 'typeParameters', childValue(this.wrapper(types, true)));
            return this.exports(id, result);
        }
        if(node.kind === 'YieldExpression') {
            const result = this.create(id, 'YieldExpression');
            const delegate = this.kind(first) === 'AsteriskToken';
            this.set(result, 'argument', this.converted(delegate ? second : first));
            this.set(result, 'delegate', boolValue(delegate));
            return result;
        }
        if(node.kind === 'ForInStatement' || node.kind === 'ForOfStatement') {
            const awaitToken = this.kind(first) === 'AwaitKeyword';
            const children = awaitToken ? node.children.slice(1) : node.children;
            const result = this.create(id, node.kind === 'ForOfStatement' ? 'ForOfStatement' : 'ForInStatement');
            if(node.kind === 'ForOfStatement') {
                this.set(result, 'await', boolValue(awaitToken));
            }
            this.set(result, 'body', this.converted(children[2] ?? -1));
            this.set(result, 'left', this.converted(children[0] ?? -1, true));
            this.set(result, 'right', this.converted(children[1] ?? -1));
            return result;
        }
        if(node.kind === 'SwitchStatement') {
            const result = this.create(id, 'SwitchStatement');
            this.set(result, 'cases', this.list(this.ts(second).children));
            this.set(result, 'discriminant', this.converted(first));
            return result;
        }
        if(node.kind === 'CaseClause' || node.kind === 'DefaultClause') {
            const result = this.create(id, 'SwitchCase');
            this.set(
                result,
                'consequent',
                this.list(node.kind === 'CaseClause' ? node.children.slice(1) : node.children),
            );
            this.set(result, 'test', node.kind === 'CaseClause' ? this.converted(first) : absent());
            return result;
        }
        if(node.kind === 'TryStatement') {
            const result = this.create(id, 'TryStatement');
            const handler = this.kind(second) === 'CatchClause' ? second : -1;
            const finalizer = handler >= 0 ? third : second;
            this.set(result, 'block', this.converted(first));
            this.set(result, 'finalizer', this.converted(finalizer));
            this.set(result, 'handler', this.converted(handler));
            return result;
        }
        if(node.kind === 'CatchClause') {
            const result = this.create(id, 'CatchClause');
            const declaration = this.kind(first) === 'VariableDeclaration' ? first : -1;
            this.set(result, 'body', this.converted(declaration >= 0 ? second : first));
            this.set(
                result,
                'param',
                childValue(
                    declaration >= 0
                        ? this.bind(
                              this.child(declaration, 0),
                              this.separated(this.child(declaration, 0), this.child(declaration, 1), 'ColonToken')
                                  ? this.child(declaration, 1)
                                  : -1,
                          )
                        : -1,
                ),
            );
            return result;
        }
        if(
            node.kind === 'ClassDeclaration' ||
            node.kind === 'ClassExpression' ||
            node.kind === 'InterfaceDeclaration'
        ) {
            return this.classNode(id, node.kind === 'InterfaceDeclaration');
        }
        if(
            [
                'MethodDeclaration',
                'MethodSignature',
                'GetAccessor',
                'SetAccessor',
                'Constructor',
                'PropertyDeclaration',
                'PropertySignature',
                'IndexSignature',
            ].includes(node.kind)
        ) {
            return this.member(id, parent);
        }
        if(node.kind === 'ClassStaticBlockDeclaration') {
            const result = this.create(id, 'StaticBlock');
            const block = node.children[node.children.length - 1] ?? -1;
            this.set(result, 'body', this.body(this.ts(block).children, id, true));
            return result;
        }
        if(node.kind === 'ImportDeclaration') {
            return this.importDeclaration(id);
        }
        if(node.kind === 'ExportDeclaration') {
            return this.exportDeclaration(id);
        }
        if(node.kind === 'NamespaceImport') {
            const result = this.create(id, 'ImportNamespaceSpecifier');
            this.set(result, 'local', this.converted(first));
            return result;
        }
        if(node.kind === 'ImportSpecifier' || node.kind === 'ExportSpecifier') {
            const local = second >= 0 ? second : first;
            const result = this.create(id, node.kind);
            this.set(
                result,
                node.kind === 'ImportSpecifier' ? 'imported' : 'exported',
                this.converted(node.kind === 'ImportSpecifier' ? first : local),
            );
            this.set(
                result,
                node.kind === 'ImportSpecifier' ? 'importKind' : 'exportKind',
                stringValue(node.semantic === '1' ? 'type' : 'value'),
            );
            this.set(result, 'local', this.converted(node.kind === 'ImportSpecifier' ? local : first));
            return result;
        }
        if(node.kind === 'ImportEqualsDeclaration') {
            const children = dataChildren(this.parser.nodes, id);
            const result = this.create(id, 'TSImportEqualsDeclaration');
            this.set(result, 'id', this.converted(children[0] ?? -1));
            this.set(result, 'importKind', stringValue(node.semantic === '1' ? 'type' : 'value'));
            this.set(result, 'moduleReference', this.converted(children[1] ?? -1));
            return this.exports(id, result);
        }
        if(node.kind === 'ExportAssignment') {
            const result = this.create(id, node.semantic === '1' ? 'TSExportAssignment' : 'ExportDefaultDeclaration');
            this.set(
                result,
                node.semantic === '1' ? 'expression' : 'declaration',
                this.converted(dataChildren(this.parser.nodes, id).at(-1) ?? -1),
            );
            if(node.semantic !== '1') {
                this.set(result, 'exportKind', stringValue('value'));
            }
            return result;
        }
        if(node.kind === 'TypeQuery') {
            const result = this.create(id, 'TSTypeQuery');
            this.set(result, 'exprName', this.converted(first));
            this.set(result, 'typeArguments', childValue(this.wrapper(node.children.slice(1), false)));
            return result;
        }
        if(node.kind === 'ExpressionWithTypeArguments') {
            const result = this.create(id, 'TSInstantiationExpression');
            this.set(result, 'expression', this.converted(first));
            this.set(result, 'typeArguments', childValue(this.wrapper(node.children.slice(1), false)));
            return result;
        }
        if(['FunctionType', 'ConstructorType', 'ConstructSignature', 'CallSignature'].includes(node.kind)) {
            const children = dataChildren(this.parser.nodes, id);
            const types: number[] = [];
            const params: number[] = [];
            let resultType = -1;
            for(const child of children) {
                if(this.isTypeParameter(child)) {
                    types.push(child);
                }
                else if(this.kind(child) === 'Parameter') {
                    params.push(child);
                }
                else {
                    resultType = child;
                }
            }
            const result = this.create(
                id,
                node.kind === 'FunctionType'
                    ? 'TSFunctionType'
                    : node.kind === 'ConstructorType'
                      ? 'TSConstructorType'
                      : node.kind === 'ConstructSignature'
                        ? 'TSConstructSignatureDeclaration'
                        : 'TSCallSignatureDeclaration',
            );
            if(node.kind === 'ConstructorType') {
                this.set(result, 'abstract', boolValue(this.hasModifier(id, 'AbstractKeyword')));
            }
            this.set(result, 'params', this.parameters(params));
            const annotation = resultType >= 0 ? this.annotation(resultType) : -1;
            if(annotation >= 0 && (node.kind === 'FunctionType' || node.kind === 'ConstructorType')) {
                this.arena.node(annotation).start = this.byte(this.ts(resultType).pos - 2);
            }
            this.set(result, 'returnType', childValue(annotation));
            this.set(result, 'typeParameters', childValue(this.wrapper(types, true)));
            return result;
        }
        if(node.kind === 'EnumDeclaration') {
            const children = dataChildren(this.parser.nodes, id);
            const name = children[0] ?? -1;
            const body = this.arena.newNode('TSEnumBody', this.bodyStart(id, this.ts(name).end), this.byte(node.end));
            this.set(body, 'members', this.list(children.slice(1)));
            const result = this.create(id, 'TSEnumDeclaration');
            this.set(result, 'body', childValue(body));
            this.set(result, 'const', boolValue(this.hasModifier(id, 'ConstKeyword')));
            this.set(result, 'declare', boolValue(this.hasModifier(id, 'DeclareKeyword')));
            this.set(result, 'id', this.converted(name));
            return this.exports(id, result);
        }
        if(node.kind === 'ModuleDeclaration') {
            return this.moduleNode(id);
        }
        if(node.kind === 'MappedType') {
            return this.mapped(id);
        }
        if(node.kind === 'ForStatement') {
            return this.forNode(id);
        }
        if(node.kind === 'NamedTupleMember') {
            const rest = this.kind(first) === 'DotDotDotToken';
            const name = rest ? second : first;
            const question = this.kind(node.children[rest ? 2 : 1] ?? -1) === 'QuestionToken';
            const type = node.children[node.children.length - 1] ?? -1;
            const result = this.create(id, 'TSNamedTupleMember');
            this.set(result, 'elementType', this.converted(type, false, id));
            this.set(result, 'label', this.converted(name));
            this.set(result, 'optional', boolValue(question));
            if(rest) {
                this.arena.node(result).start = this.start(name);
                const wrapper = this.create(id, 'TSRestType');
                this.set(wrapper, 'typeAnnotation', childValue(result));
                return wrapper;
            }
            return result;
        }
        if(node.kind === 'TypePredicate') {
            const asserts = this.kind(first) === 'AssertsKeyword';
            const name = asserts ? second : first;
            const type = node.children[asserts ? 2 : 1] ?? -1;
            const result = this.create(id, 'TSTypePredicate');
            this.set(result, 'asserts', boolValue(asserts));
            this.set(result, 'parameterName', this.converted(name));
            this.set(result, 'typeAnnotation', absent());
            if(type >= 0) {
                const annotation = this.annotation(type);
                const child = this.arena.node(annotation).child('typeAnnotation');
                this.arena.node(annotation).start = this.arena.node(child).start;
                this.arena.node(annotation).end = this.arena.node(child).end;
                this.set(result, 'typeAnnotation', childValue(annotation));
            }
            return result;
        }
        if(node.kind === 'TaggedTemplateExpression') {
            const template = node.children[node.children.length - 1] ?? -1;
            const result = this.create(id, 'TaggedTemplateExpression');
            this.set(result, 'quasi', this.converted(template));
            this.set(result, 'tag', this.converted(first));
            this.set(
                result,
                'typeArguments',
                childValue(
                    this.wrapper(node.children.slice(this.kind(second) === 'QuestionDotToken' ? 2 : 1, -1), false),
                ),
            );
            return result;
        }
        if(node.kind === 'MetaProperty') {
            this.scanner.pos = node.pos;
            this.scanner.scan();
            const meta = this.arena.newNode('Identifier', this.byte(this.scanner.start), this.byte(this.scanner.pos));
            this.set(meta, 'decorators', listValue([]));
            this.set(meta, 'name', stringValue(this.spellings.get(node.operator) ?? panic('unknown meta keyword')));
            this.set(meta, 'optional', boolValue(false));
            this.set(meta, 'typeAnnotation', absent());
            const result = this.create(id, 'MetaProperty');
            this.set(result, 'meta', childValue(meta));
            this.set(result, 'property', this.converted(first));
            return result;
        }
        if(node.kind === 'ImportType') {
            return this.importType(id);
        }
        return panic(`ESTree conversion not yet represented: ${node.kind} at ${this.start(id)}`);
    }
    template(id: number, tail: boolean): number {
        const result = this.create(id, 'TemplateElement');
        this.set(result, 'tail', boolValue(tail));
        this.set(
            result,
            'value',
            templateValue(this.ts(id).raw, this.ts(id).text, validTemplate(id, this.parser.nodes, this.parents)),
        );
        return result;
    }
}
