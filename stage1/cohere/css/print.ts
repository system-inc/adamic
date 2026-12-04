// cohere CSS printer-postcss, declaration/rule printers, and value-group printers.
import type { Tree } from './tree.ts';
import { compose } from './compose.ts';
import { ByteView } from './byte_view.ts';
import { utf8Length } from 'adamic';
import { quote } from '../selector/nodes.ts';
import { adjustStrings, printString } from '../css_strings/strings.ts';
import { adjustNumbers } from '../css_numbers/numbers.ts';
import { Documents } from './print_doc.ts';
import { Node } from './node.ts';
import {
    Path,
    lower,
    maybeLower,
    inlineLast,
    emptyBefore,
    control,
    placeholder,
    operator,
    word,
    valueWord,
    inlineValue,
    pair,
    parens,
    mapItem,
    breakList,
    precedeSoft,
    hasNewline,
    nextEmpty,
} from './print_utilities.ts';
export type PrintOptions = {
    readonly width: number;
    readonly tabWidth: number;
    readonly tabs: boolean;
    readonly single: boolean;
    readonly trailingComma: string;
};
export const defaults: PrintOptions = { width: 80, tabWidth: 2, tabs: false, single: false, trailingComma: 'all' };
const knownUnits: readonly string[] =
    'em rem ex rex cap rcap ch rch ic ric lh rlh vw svw lvw dvw vh svh lvh dvh vi svi lvi dvi vb svb lvb dvb vmin svmin lvmin dvmin vmax svmax lvmax dvmax cm mm q in pt pc px deg grad rad turn s ms hz khz dpi dpcm dppx x cqw cqh cqi cqb cqmin cqmax fr'.split(
        ' ',
    );
export class Printer {
    readonly tree: Tree;
    readonly text: string;
    readonly bytes: ByteView;
    readonly options: PrintOptions;
    readonly scss: boolean;
    readonly docs = new Documents();
    constructor(tree: Tree, text: string, options: PrintOptions, scss: boolean) {
        this.tree = tree;
        this.text = text;
        this.bytes = new ByteView(text);
        this.options = options;
        this.scss = scss;
    }
    adjusted(value: string): string {
        return adjustNumbers(adjustStrings(value, this.options.single));
    }
    textOf(node: Node): string {
        return this.bytes.slice(node.start(), node.end());
    }
    list(path: Path, key: string): number[] {
        const printed: number[] = [];
        for(let index = 0; index < path.node().list(key).length; index++)
            printed.push(this.print(path.child(key, index)));
        return printed;
    }
    sequence(path: Path): number {
        const documents = this.docs;
        const parts: number[] = [];
        const nodes = path.node().list('nodes');
        for(let index = 0; index < nodes.length; index++) {
            const child = path.child('nodes', index);
            const node = child.node();
            const previous = child.sibling(-1);
            const next = child.sibling(1);
            parts.push(
                previous.type() === 'css-comment' && previous.string('text').trim() === 'prettier-ignore'
                    ? documents.text(this.textOf(node))
                    : this.print(child),
            );
            if(index === nodes.length - 1) continue;
            if(
                (next.type() === 'css-comment' &&
                    !hasNewline(this.bytes, next.start(), true) &&
                    node.type() !== 'front-matter') ||
                (next.type() === 'css-atrule' && next.string('name') === 'else' && node.type() !== 'css-comment')
            )
                parts.push(documents.text(' '));
            else {
                parts.push(documents.hard());
                if(nextEmpty(this.bytes, node.end()) && node.type() !== 'front-matter') parts.push(documents.hard());
            }
        }
        return documents.concat(parts);
    }
    namespace(node: Node): number {
        const documents = this.docs;
        return !node.truth('namespace')
            ? documents.text('')
            : documents.text(`${node.data().booleans.get('namespace') ? '' : node.string('namespace').trim()}|`);
    }
    print(path: Path): number {
        const node = path.node();
        const parent = path.up(1);
        const documents = this.docs;
        const value = node.string('value');
        const child = (key: string) => {
            if(node.data().strings.has(key)) throw new Error(`Unexpected PostCSS node type: ${quote('')}.`);
            return this.print(path.child(key));
        };
        if(node.index < 0) return documents.text('');
        if(node.data().literal) return documents.text(node.data().literalValue);
        switch(node.type()) {
            case 'front-matter':
                return ['yaml', 'toml'].includes(node.string('language')) && node.string('value').trim() === ''
                    ? documents.concat([
                          documents.text(node.string('startDelimiter') + node.string('explicitLanguage')),
                          documents.hard(),
                          documents.text(node.string('endDelimiter')),
                      ])
                    : documents.text(node.string('raw'));
            case 'css-root': {
                let after = node.raw('after').trim();
                if(after.startsWith(';')) after = after.slice(1).trim();
                return documents.concat([
                    node.child('frontMatter').index >= 0
                        ? documents.concat([
                              child('frontMatter'),
                              documents.hard(),
                              node.list('nodes').length > 0 ? documents.hard() : documents.text(''),
                          ])
                        : documents.text(''),
                    this.sequence(path),
                    documents.text(after === '' ? '' : ` ${after}`),
                    node.list('nodes').length > 0 ? documents.hard() : documents.text(''),
                ]);
            }
            case 'css-comment':
                return documents.text(
                    node.truth('inline') || node.child('raws').truth('inline')
                        ? this.textOf(node).trimEnd()
                        : this.textOf(node),
                );
            case 'css-rule': {
                const selector = node.child('selector');
                let block = documents.text(';');
                if(node.truth('nodes'))
                    block = documents.concat([
                        selector.type() === 'selector-unknown' && inlineLast(selector.string('value'))
                            ? documents.line()
                            : documents.text(selector.index >= 0 ? ' ' : ''),
                        documents.text('{'),
                        node.list('nodes').length > 0
                            ? documents.indent(documents.concat([documents.hard(), this.sequence(path)]))
                            : documents.text(''),
                        documents.hard(),
                        documents.text('}'),
                        documents.text(
                            /^@[^\n\r\u2028\u2029]+:[^\n\r\u2028\u2029]*$/.test(selector.string('value')) ? ';' : '',
                        ),
                    ]);
                return documents.concat([
                    child('selector'),
                    documents.text(node.truth('important') ? ' !important' : ''),
                    block,
                ]);
            }
            case 'css-decl':
                return this.declaration(path);
            case 'css-atrule':
                return this.atRule(path);
            case 'media-query-list': {
                const parts: number[] = [];
                for(let index = 0; index < node.list('nodes').length; index++) {
                    const childPath = path.child('nodes', index);
                    if(childPath.node().type() === 'media-query' && childPath.node().string('value') === '') continue;
                    parts.push(this.print(childPath));
                }
                return documents.group(documents.indent(documents.join(documents.line(), parts)));
            }
            case 'media-query':
                return documents.concat([
                    documents.join(documents.text(' '), this.list(path, 'nodes')),
                    documents.text(path.last() ? '' : ','),
                ]);
            case 'media-type':
            case 'media-value':
                return documents.text(this.adjusted(value));
            case 'media-feature-expression':
                return node.truth('nodes')
                    ? documents.concat([documents.text('('), ...this.list(path, 'nodes'), documents.text(')')])
                    : documents.text(value);
            case 'media-feature':
                return documents.text(maybeLower(adjustStrings(value.replace(/ +/g, ' '), this.options.single)));
            case 'media-colon':
                return documents.text(`${value} `);
            case 'media-keyword':
                return documents.text(adjustStrings(value, this.options.single));
            case 'media-url':
                return documents.text(
                    adjustStrings(value.replace(/^url\(\s+/i, 'url(').replace(/\s+\)$/, ')'), this.options.single),
                );
            case 'media-unknown':
                return documents.text(value);
            case 'selector-root':
                return documents.group(
                    documents.concat([
                        path.insideRule(['custom-selector'])
                            ? documents.concat([
                                  documents.text(path.ancestor('css-atrule').string('customSelector')),
                                  documents.line(),
                              ])
                            : documents.text(''),
                        documents.join(
                            documents.concat([
                                documents.text(','),
                                path.insideRule(['extend', 'custom-selector', 'nest'])
                                    ? documents.line()
                                    : documents.hard(),
                            ]),
                            this.list(path, 'nodes'),
                        ),
                    ]),
                );
            case 'selector-selector': {
                const body = documents.concat(this.list(path, 'nodes'));
                return documents.group(node.list('nodes').length > 2 ? documents.indent(body) : body);
            }
            case 'selector-comment':
            case 'selector-nesting':
                return documents.text(value);
            case 'selector-string':
                return documents.text(adjustStrings(value, this.options.single));
            case 'selector-tag': {
                let adjusted = value;
                if(path.sibling(-1).type() !== 'selector-nesting') {
                    if(
                        path.ancestor('css-atrule').string('name').toLowerCase().endsWith('keyframes') &&
                        ['from', 'to'].includes(lower(value))
                    )
                        adjusted = lower(value);
                    adjusted = adjustNumbers(adjusted);
                }
                return documents.concat([this.namespace(node), documents.text(adjusted)]);
            }
            case 'selector-id':
                return documents.text(`#${value}`);
            case 'selector-class':
                return documents.text(`.${this.adjusted(value)}`);
            case 'selector-attribute': {
                let attr = adjustStrings(value.trim(), this.options.single);
                let flag = '';
                const match = /^([^\n\r\u2028\u2029]+?)\s+([a-z])$/i.exec(attr);
                if(match !== null) {
                    attr = match[1] ?? '';
                    flag = match[2] ?? '';
                }
                if(attr !== '' && !attr.includes('"') && !attr.includes("'")) {
                    const quoteMark = this.options.single ? "'" : '"';
                    attr = quoteMark + attr + quoteMark;
                }
                if(flag !== '') attr += ` ${flag}`;
                const parts: number[] = [];
                const lines = attr.split('\n');
                for(let index = 0; index < lines.length; index++) {
                    if(index > 0) parts.push(documents.literal());
                    parts.push(documents.text(lines[index] ?? ''));
                }
                return documents.concat([
                    documents.text('['),
                    this.namespace(node),
                    documents.text(node.string('attribute').trim() + node.string('operator')),
                    documents.concat(parts),
                    documents.text(node.truth('insensitive') ? ' i]' : ']'),
                ]);
            }
            case 'selector-combinator': {
                if(['+', '>', '~', '>>>'].includes(value))
                    return documents.concat([
                        parent.type() === 'selector-selector' && parent.list('nodes')[0] === node.index
                            ? documents.text('')
                            : documents.line(),
                        documents.text(value),
                        documents.text(path.last() ? '' : ' '),
                    ]);
                const adjusted = this.adjusted(value.trim());
                return documents.concat([
                    value.trimStart().startsWith('(') ? documents.line() : documents.text(''),
                    adjusted === '' ? documents.line() : documents.text(adjusted),
                ]);
            }
            case 'selector-universal':
                return documents.concat([this.namespace(node), documents.text(value)]);
            case 'selector-pseudo':
                return documents.concat([
                    documents.text(maybeLower(value)),
                    node.list('nodes').length > 0
                        ? documents.group(
                              documents.concat([
                                  documents.text('('),
                                  documents.indent(
                                      documents.concat([
                                          documents.soft(),
                                          documents.join(
                                              documents.concat([documents.text(','), documents.line()]),
                                              this.list(path, 'nodes'),
                                          ),
                                      ]),
                                  ),
                                  documents.soft(),
                                  documents.text(')'),
                              ]),
                          )
                        : documents.text(''),
                ]);
            case 'selector-unknown': {
                if(path.ancestor('css-rule').truth('isScssNestedProperty'))
                    return documents.text(this.adjusted(maybeLower(value)));
                if(parent.raw('selector') !== '')
                    return documents.text(
                        this.bytes.slice(parent.start(), parent.start() + utf8Length(parent.raw('selector'))).trim(),
                    );
                if(
                    parent.type() === 'value-paren_group' &&
                    path.up(2).type() === 'value-func' &&
                    path.up(2).string('value') === 'selector'
                ) {
                    const text = this.bytes.slice(parent.child('open').end() + 1, parent.child('close').start()).trim();
                    return inlineLast(text)
                        ? documents.concat([documents.add('break'), documents.text(text)])
                        : documents.text(text);
                }
                return documents.text(value);
            }
            case 'value-root':
            case 'value-value':
                return child('group');
            case 'value-comment':
                return node.truth('inline')
                    ? documents.suffix(documents.text(this.textOf(node).trimEnd()))
                    : documents.text(this.textOf(node));
            case 'value-comma_group':
                return this.comma(path);
            case 'value-paren_group':
                return this.parentheses(path);
            case 'value-func':
                return documents.concat([
                    documents.text(value),
                    documents.text(
                        path.insideRule(['supports']) && ['not', 'and', 'or'].includes(lower(value)) ? ' ' : '',
                    ),
                    child('group'),
                ]);
            case 'value-paren':
            case 'value-operator':
            case 'value-unicode-range':
            case 'value-unknown':
                return documents.text(value);
            case 'value-number': {
                let number =
                    value.length === 1
                        ? value
                        : value
                              .toLowerCase()
                              .replace(/^([+-]?[\d.]+e)(?:\+|(-))?0*(\d)/, '$1$2$3')
                              .replace(/^([+-]?[\d.]+)e[+-]?0+$/, '$1')
                              .replace(/^([+-])?\./, '$10.')
                              .replace(/(\.\d+?)0+(e|$)/, '$1$2')
                              .replace(/\.(e|$)/, '$1');
                number = number.replace(/\.0($|e)/, '$1');
                const rawUnit = node.string('unit');
                const lowerUnit = lower(rawUnit);
                const known = knownUnits;
                const unit = !known.includes(lowerUnit)
                    ? rawUnit
                    : lowerUnit === 'q'
                      ? 'Q'
                      : lowerUnit === 'hz'
                        ? 'Hz'
                        : lowerUnit === 'khz'
                          ? 'kHz'
                          : lowerUnit;
                return documents.text(number + unit);
            }
            case 'value-word':
                return documents.text(
                    (node.truth('isColor') && node.truth('isHex')) ||
                        ['initial', 'inherit', 'unset', 'revert'].includes(lower(value))
                        ? lower(value)
                        : value,
                );
            case 'value-colon':
                return documents.group(
                    documents.concat([
                        documents.text(value),
                        path.sibling(-1).string('value').endsWith('\\') || path.insideFunc('url')
                            ? documents.text('')
                            : documents.line(),
                    ]),
                );
            case 'value-string': {
                const quoteMark = node.raw('quote');
                return documents.text(printString(quoteMark + value + quoteMark, this.options.single));
            }
            case 'value-atword':
                return documents.text(`@${value}`);
            default:
                throw new Error(`Unexpected PostCSS node type: ${quote(node.type())}.`);
        }
    }
    declaration(path: Path): number {
        const node = path.node();
        const parent = path.up(1);
        const documents = this.docs;
        const between = node.raw('between');
        const trimmed = between.trim();
        const colon = trimmed === ':';
        const stringValue = node.data().strings.has('value');
        let value = stringValue ? documents.text(node.string('value')) : this.print(path.child('value'));
        if(
            node.child('value').type() === 'value-root' &&
            node.child('value').child('group').type() === 'value-value' &&
            lower(node.string('prop')) === 'composes'
        )
            value = documents.removeLines(value);
        if(!colon && inlineLast(trimmed) && !breakList(path.child('value').child('group').child('group')))
            value = documents.indent(documents.concat([documents.hard(), documents.dedent(value)]));
        const prop =
            (parent.type() === 'css-atrule' && parent.truth('variable')) || path.icss()
                ? node.string('prop')
                : maybeLower(node.string('prop'));
        let space = ' ';
        if(
            node.truth('extend') ||
            (stringValue && /^ *$/.test(node.string('value'))) ||
            (!(between.endsWith(' ') && colon) &&
                node.truth('isNested') &&
                (placeholder(node.child('value').child('group').child('group')) ||
                    placeholder(
                        new Node(this.tree, node.child('value').child('group').child('group').list('groups')[0] ?? -1),
                    )))
        )
            space = '';
        const flag = (name: string, pattern: RegExp, suffix: string) =>
            node.raw(name) !== '' ? node.raw(name).replace(pattern, suffix) : node.truth(name) ? suffix : '';
        let ending = documents.text(';');
        if(node.truth('nodes'))
            ending = documents.concat([
                documents.text(' {'),
                node.list('nodes').length > 0
                    ? documents.indent(documents.concat([documents.soft(), this.sequence(path)]))
                    : documents.text(''),
                documents.soft(),
                documents.text('}'),
            ]);
        else if(
            node.string('prop').startsWith('@prettier-placeholder') &&
            !parent.child('raws').truth('semicolon') &&
            this.bytes.slice(node.end() - 1, node.end()) !== ';'
        )
            ending = documents.text('');
        return documents.concat([
            documents.text(node.raw('before').replace(/[\s;]/g, '')),
            documents.text(prop),
            documents.text(trimmed.startsWith('//') ? ' ' : ''),
            documents.text(trimmed),
            documents.text(space),
            value,
            documents.text(flag('important', /\s*!\s*important/i, ' !important')),
            documents.text(flag('scssDefault', /\s*!default/i, ' !default')),
            documents.text(flag('scssGlobal', /\s*!global/i, ' !global')),
            ending,
        ]);
    }
    atRule(path: Path): number {
        const node = path.node();
        const parent = path.up(1);
        const documents = this.docs;
        const name = node.string('name');
        const params = node.child('params');
        const selector = node.child('selector');
        const template = name.startsWith('prettier-placeholder');
        const detached = /^\(\s*\)$/.test(node.raw('params'));
        const printedName = detached || name.endsWith(':') || template ? name : maybeLower(name);
        let printedParams = documents.text('');
        if(node.truth('params')) {
            let leading = documents.text(detached ? '' : ' ');
            if(template) {
                const after = node.raw('afterName');
                if(after === '') leading = documents.text('');
                else if(!name.endsWith(':')) {
                    if(/^\s*\n\s*\n/.test(after)) leading = documents.concat([documents.hard(), documents.hard()]);
                    else if(/^\s*\n/.test(after)) leading = documents.hard();
                }
            }
            printedParams = documents.concat([
                leading,
                node.data().strings.has('params')
                    ? documents.text(node.string('params'))
                    : this.print(path.child('params')),
            ]);
        }
        const printedSelector =
            selector.index < 0
                ? documents.text('')
                : documents.indent(documents.concat([documents.text(' '), this.print(path.child('selector'))]));
        let printedValue = documents.text(name === 'else' ? ' ' : '');
        if(node.truth('value')) {
            let after = documents.text('');
            if(control(node, this.scss)) {
                const group = node.child('value').child('group').child('group');
                after =
                    group.type() === 'value-paren_group' &&
                    !group.data().nulls.has('open') &&
                    !group.data().nulls.has('close')
                        ? documents.text(' ')
                        : documents.line();
            }
            printedValue = documents.group(
                documents.concat([documents.text(' '), this.print(path.child('value')), after]),
            );
        }
        let ending = documents.text(';');
        if(node.truth('nodes')) {
            let opening = documents.text(control(node, this.scss) ? '' : ' ');
            if(
                !control(node, this.scss) &&
                ((selector.index >= 0 &&
                    !selector.truth('nodes') &&
                    selector.data().strings.has('value') &&
                    inlineLast(selector.string('value'))) ||
                    (selector.index < 0 && node.data().strings.has('params') && inlineLast(node.string('params'))))
            )
                opening = documents.line();
            ending = documents.concat([
                opening,
                documents.text('{'),
                node.list('nodes').length > 0
                    ? documents.indent(documents.concat([documents.soft(), this.sequence(path)]))
                    : documents.text(''),
                documents.soft(),
                documents.text('}'),
            ]);
        }
        else if(
            (template &&
                !parent.child('raws').truth('semicolon') &&
                this.bytes.slice(node.end() - 1, node.end()) !== ';') ||
            (name === 'import' && params.type() === 'value-unknown' && params.string('value').endsWith(';'))
        )
            ending = documents.text('');
        return documents.concat([
            documents.text(`@${printedName}`),
            printedParams,
            printedSelector,
            printedValue,
            ending,
        ]);
    }
    trailing(path: Path): number {
        const documents = this.docs;
        const node = path.node();
        const parent = path.up(1);
        const grand = path.up(2);
        if(
            grand.type() === 'value-func' &&
            lower(grand.string('value')) === 'var' &&
            node.truth('source') &&
            this.bytes.slice(node.start(), parent.child('close').start()).trimEnd().endsWith(',')
        )
            return documents.text(',');
        if(
            node.type() !== 'value-comment' &&
            !(
                node.type() === 'value-comma_group' &&
                node.list('groups').every((group) => new Node(this.tree, group).type() === 'value-comment')
            ) &&
            ['es5', 'all'].includes(this.options.trailingComma) &&
            mapItem(path.parent(), this.scss)
        )
            return documents.ifBreak(documents.text(','));
        return documents.text('');
    }
    parentheses(path: Path): number {
        const node = path.node();
        const parent = path.up(1);
        const documents = this.docs;
        const groups = node.list('groups');
        const printed = this.list(path, 'groups');
        const first = new Node(this.tree, groups[0] ?? -1);
        if(
            parent.type() === 'value-func' &&
            lower(parent.string('value')) === 'url' &&
            (groups.length === 1 ||
                (first.type() === 'value-comma_group' &&
                    new Node(this.tree, first.list('groups')[0] ?? -1).type() === 'value-word' &&
                    new Node(this.tree, first.list('groups')[0] ?? -1).string('value').startsWith('data:')))
        )
            return documents.concat([
                node.child('open').index < 0 ? documents.text('') : this.print(path.child('open')),
                documents.join(documents.text(','), printed),
                node.child('close').index < 0 ? documents.text('') : this.print(path.child('close')),
            ]);
        if(node.child('open').index < 0) {
            const joined: number[] = [];
            for(let index = 0; index < printed.length; index++) {
                joined.push(
                    documents.concat([
                        printed[index] ?? 0,
                        index < printed.length - 1 ? documents.text(',') : documents.text(''),
                    ]),
                );
            }
            const force = breakList(path);
            if(force)
                return documents.indent(documents.concat([documents.hard(), documents.join(documents.hard(), joined)]));
            const fill: number[] = [];
            for(let index = 0; index < joined.length; index++) {
                if(index > 0) fill.push(documents.line());
                fill.push(joined[index] ?? 0);
            }
            const parts: number[] = precedeSoft(path) ? [documents.soft()] : [];
            parts.push(documents.fill(fill));
            return documents.indent(documents.group(documents.concat(parts)));
        }
        const parts: number[] = [];
        for(let index = 0; index < groups.length; index++) {
            const childPath = path.child('groups', index);
            const child = childPath.node();
            const childGroups = child.list('groups');
            let document = printed[index] ?? 0;
            if(
                pair(child) &&
                new Node(this.tree, childGroups[0] ?? -1).type() !== 'value-paren_group' &&
                childGroups.length > 2 &&
                new Node(this.tree, childGroups[2] ?? -1).type() === 'value-paren_group'
            ) {
                const outer = documents.at(document);
                const middle = documents.at(outer.parts[0] ?? 0);
                if(
                    outer.kind === 'group' &&
                    middle.kind === 'indent' &&
                    documents.at(middle.parts[0] ?? 0).kind === 'fill'
                )
                    document = documents.group(documents.dedent(document));
            }
            const one: number[] = [
                document,
                index === groups.length - 1 ? this.trailing(childPath) : documents.text(','),
            ];
            if(index < groups.length - 1 && child.type() === 'value-comma_group' && childGroups.length > 0) {
                let last = new Node(this.tree, childGroups[childGroups.length - 1] ?? -1);
                if(!last.truth('source') && last.child('close').index >= 0) last = last.child('close');
                if(last.truth('source') && nextEmpty(this.bytes, last.end())) one.push(documents.hard());
            }
            parts.push(documents.concat(one));
        }
        const pg = parent.list('groups');
        const position = pg.indexOf(node.index);
        const isKey =
            pair(parent) && position >= 0 && new Node(this.tree, pg[position + 1] ?? -1).type() === 'value-colon';
        const previous = new Node(this.tree, pg[position - 1] ?? -1);
        const config =
            parens(node) &&
            groups.every((group) => new Node(this.tree, group).type() === 'value-comma_group') &&
            parent.type() === 'value-comma_group' &&
            valueWord(previous, 'with');
        const document = documents.group(
            documents.concat([
                node.child('open').index < 0 ? documents.text('') : this.print(path.child('open')),
                documents.indent(documents.concat([documents.soft(), documents.join(documents.line(), parts)])),
                documents.soft(),
                documents.boundary(),
                node.child('close').index < 0 ? documents.text('') : this.print(path.child('close')),
            ]),
            config || (mapItem(path, this.scss) && !isKey),
        );
        return config || isKey ? documents.dedent(document) : document;
    }
    comma(path: Path): number {
        const valueNode = path.node();
        const parent = path.up(1);
        const grand = path.up(2);
        const documents = this.docs;
        const groups = valueNode.list('groups');
        const printed = this.list(path, 'groups');
        const prop = lower(path.ancestor('css-decl').string('prop'));
        const at = path.ancestor('css-atrule');
        const grid =
            prop !== '' && parent.type() === 'value-value' && (prop === 'grid' || prop.startsWith('grid-template'));
        const directive = control(at, this.scss);
        let parts: number[] = [documents.text('')];
        const append = function(doc: number) {
            const last = parts.length - 1;
            parts[last] = documents.concat([parts[last] ?? 0, doc]);
        };
        const atIndex = (position: number) => new Node(this.tree, groups[position] ?? -1);
        const color = (node: Node) =>
            node.type() === 'value-func' &&
            [
                'red',
                'green',
                'blue',
                'alpha',
                'a',
                'rgb',
                'hue',
                'h',
                'saturation',
                's',
                'lightness',
                'l',
                'whiteness',
                'w',
                'blackness',
                'b',
                'tint',
                'shade',
                'blend',
                'blenda',
                'contrast',
                'hsl',
                'hsla',
                'hwb',
                'hwba',
            ].includes(lower(node.string('value')));
        const fontSize = (node: Node) =>
            node.type() === 'value-number' ||
            (node.type() === 'value-func' &&
                (['var', 'calc', 'min', 'max', 'clamp'].includes(lower(node.string('value'))) ||
                    lower(node.string('value')).startsWith('--')));
        let interpolation = false;
        let didBreak = false;
        for(let index = 0; index < groups.length; index++) {
            const prev = atIndex(index - 1);
            const current = atIndex(index);
            const next = atIndex(index + 1);
            const nextNext = atIndex(index + 2);
            const cv = current.string('value');
            const nv = next.string('value');
            if(inlineValue(current) && next.index < 0) {
                append(documents.suffix(documents.concat([documents.text(' '), printed[index] ?? 0])));
                continue;
            }
            append(printed[index] ?? 0);
            if(path.insideFunc('url')) {
                if(operator(next, '+') || operator(current, '+')) append(documents.text(' '));
                continue;
            }
            if(
                path.insideRule(['forward']) &&
                current.type() === 'value-word' &&
                cv !== '' &&
                valueWord(prev, 'as') &&
                operator(next, '*')
            )
                continue;
            if(path.insideRule(['utility']) && current.type() === 'value-word' && operator(next, '*')) continue;
            if(next.index < 0) continue;
            if(
                this.scss &&
                valueWord(next, ';') &&
                parent.type() === 'value-paren_group' &&
                path.key() === 'groups' &&
                grand.type() === 'value-func' &&
                path.key(1) === 'group' &&
                grand.string('value') === 'if'
            )
                continue;
            if(current.type() === 'value-word' && placeholder(next) && current.end() === next.start()) continue;
            if(current.type() === 'value-string' && current.truth('quoted')) {
                const open = cv.lastIndexOf('#{');
                const close = cv.lastIndexOf('}');
                if(open >= 0 && close >= 0) interpolation = open > close;
                else if(open >= 0) interpolation = true;
                else if(close >= 0) interpolation = false;
            }
            if(interpolation || current.type() === 'value-colon' || next.type() === 'value-colon') continue;
            if(current.type() === 'value-atword' && (cv === '' || cv.endsWith('['))) continue;
            if(next.type() === 'value-word' && nv.startsWith(']')) continue;
            if(cv === '~') continue;
            if(current.type() !== 'value-string' && cv !== '' && cv.includes('\\') && next.type() !== 'value-comment')
                continue;
            if(
                prev.string('value') !== '' &&
                prev.string('value').indexOf('\\') === prev.string('value').length - 1 &&
                operator(current, '/')
            )
                continue;
            if(cv === '\\') continue;
            if(
                cv === '$$' &&
                current.type() === 'value-func' &&
                next.type() === 'value-word' &&
                !next.child('raws').truth('before')
            )
                continue;
            if(
                valueWord(current, '#') ||
                valueWord(current, '{') ||
                valueWord(next, '}') ||
                (valueWord(next, '{') && emptyBefore(next)) ||
                (valueWord(current, '}') && emptyBefore(next))
            )
                continue;
            if(cv === '--' && valueWord(next, '#')) continue;
            const math = operator(current);
            const nextMath = operator(next);
            if(((math && valueWord(next, '#')) || (nextMath && valueWord(current, '}'))) && emptyBefore(next)) continue;
            if(operator(next, '+') && path.insideFunc('type') && emptyBefore(next)) continue;
            if(prev.index < 0 && operator(current, '/')) continue;
            if(path.insideFunc('calc') && (operator(current, '+-') || operator(next, '+-')) && emptyBefore(next))
                continue;
            if(this.scss && operator(current, '-') && next.type() === 'value-func' && current.end() !== next.start()) {
                append(documents.text(' '));
                continue;
            }
            const adjuster =
                operator(current, '+-') &&
                index === 0 &&
                (next.type() === 'value-number' || next.truth('isHex')) &&
                color(grand) &&
                !emptyBefore(next);
            const before =
                nextNext.type() === 'value-func' || word(nextNext) || current.type() === 'value-func' || word(current);
            const after = next.type() === 'value-func' || word(next) || prev.type() === 'value-func' || word(prev);
            if(
                !(operator(next, '*') || operator(current, '*')) &&
                !path.insideFunc('calc') &&
                !adjuster &&
                ((operator(next, '/') && !before) ||
                    (operator(current, '/') && !after) ||
                    (operator(next, '+') && !before) ||
                    (operator(current, '+') && !after) ||
                    operator(next, '-') ||
                    operator(current, '-')) &&
                (emptyBefore(next) || (math && (prev.index < 0 || operator(prev))))
            )
                continue;
            if(this.scss && operator(current, '-') && parens(next) && current.end() === next.child('open').start())
                continue;
            if(inlineValue(current)) {
                parts.push(
                    parent.type() === 'value-paren_group' ? documents.dedent(documents.hard()) : documents.hard(),
                );
                parts.push(documents.text(''));
                continue;
            }
            if(
                directive &&
                ((next.type() === 'value-word' &&
                    ['==', '!=', '<', '>', '<=', '>=', 'and', 'or', 'not'].includes(nv)) ||
                    valueWord(current, 'in') ||
                    (current.type() === 'value-word' && ['from', 'through', 'end'].includes(cv)))
            ) {
                append(documents.text(' '));
                continue;
            }
            if(lower(at.string('name')) === 'namespace') {
                append(documents.text(' '));
                continue;
            }
            if(grid) {
                if(current.truth('source') && next.truth('source') && current.line() !== next.line()) {
                    parts.push(documents.hard());
                    parts.push(documents.text(''));
                    didBreak = true;
                }
                else append(documents.text(' '));
                continue;
            }
            if(prop === 'font' || prop.startsWith('--')) {
                if(operator(next, '/') && emptyBefore(next) && fontSize(current)) continue;
                if(operator(current, '/') && emptyBefore(current) && fontSize(prev)) continue;
            }
            if(nextMath) {
                append(documents.text(' '));
                continue;
            }
            if(nv === '...') continue;
            if(placeholder(current) && placeholder(next) && current.end() === next.start()) continue;
            if(placeholder(current) && parens(next) && current.end() === next.child('open').start()) {
                parts.push(documents.soft());
                parts.push(documents.text(''));
                continue;
            }
            if(cv === 'with' && parens(next)) {
                parts = [documents.concat([documents.fill(parts), documents.text(' ')])];
                continue;
            }
            if(cv.endsWith('#') && nv === '{' && parens(next.child('group'))) continue;
            if(inlineValue(next) && nextNext.index < 0) continue;
            if(
                at.index < 0 &&
                current.type() === 'value-comment' &&
                !current.truth('inline') &&
                groups.slice(0, index).every((group) => new Node(this.tree, group).type() === 'value-comment')
            ) {
                parts.push(documents.dedent(documents.line()));
                parts.push(documents.text(''));
                continue;
            }
            parts.push(documents.line());
            parts.push(documents.text(''));
        }
        if(groups.some((group) => inlineValue(new Node(this.tree, group)))) append(documents.add('break'));
        if(didBreak) parts = [documents.text(''), documents.hard(), ...parts];
        if(directive) return documents.group(documents.indent(documents.concat(parts)));
        if(groups.length === 2 && at.string('name') === 'import' && atIndex(0).string('value') === 'url')
            return documents.group(documents.fill(parts));
        return documents.group(documents.indent(documents.fill(parts)));
    }
}
export type FormatResultType =
    { readonly kind: 'Formatted'; readonly text: string } | { readonly kind: 'Refused'; readonly message: string };
export function format(text: string, scss = false, options: PrintOptions = defaults): FormatResultType {
    // cohere's formatWithParser, as core.js's normalizeInputAndOptions: a leading `U+FEFF` comes off before the
    // parser and the printer see the text, and stays off. postcss drops it too, so a printer handed it would slice
    // comments one character off the offsets postcss gave.
    const unmarked = text[0] === '\ufeff' ? text.slice(1) : text;
    // core.js's coreFormat: text that String.prototype.trim empties, a lone U+00A0 among it, formats to nothing before
    // any parser sees it, where postcss would call U+00A0 an unknown word.
    if(unmarked.trim() === '') return { kind: 'Formatted', text: '' };
    const parsed = compose(unmarked, scss);
    if(parsed.kind === 'Refused') return parsed;
    const front = new Node(parsed.tree, parsed.tree.root).child('frontMatter');
    if(front.string('language') === 'yaml' && front.string('value').trim() !== '') {
        const language = scss ? 'scss' : 'css';
        return {
            kind: 'Refused',
            message: quote(
                `${language}: yaml front matter is formatted by the yaml printer, which css.Format cannot reach`,
            ),
        };
    }
    try {
        const printer = new Printer(parsed.tree, unmarked, options, scss);
        const root = new Path(parsed.tree, [parsed.tree.root], [''], [-1]);
        return {
            kind: 'Formatted',
            text: printer.docs.print(printer.print(root), options.width, options.tabWidth, options.tabs),
        };
    }
    catch(error) {
        return {
            kind: 'Refused',
            message: quote(`${scss ? 'scss' : 'css'}: ${error instanceof Error ? error.message : 'printer error'}`),
        };
    }
}
