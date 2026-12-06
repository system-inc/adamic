"""Write the shouting rule's vocabulary tables, policy_data.a, from cohere's pinned policy/Shouting.json.

Run from anywhere: python3 stage1/cohere/lint/rules/nexus-consistency-no-shouting/testdata/generate.py
--check compares instead of writing, and exits 1 when the tables would change.

The file is read as cohere's internal/text_rules/shouting/vocabulary.go reads it, refusing a key it doesn't name, so a
new kind of entry stops the generator rather than vanishing. Each table keeps the file's order: every allowed group's
tokens in turn, then the two-letter words. A word is written into single quotes as it stands, so a word that isn't
capitals, digits and underscores, the only characters an uppercase token holds, is refused.
"""
import argparse
import json
import pathlib
import re
import sys

rule = pathlib.Path(__file__).resolve().parents[1]
repository = rule.parents[4]
generator = 'stage1/cohere/lint/rules/nexus-consistency-no-shouting/testdata/generate.py'
keys = {
    'vocabulary': {'about', 'allowed', 'shoutedTwoLetterWords'},
    'allowed group': {'reason', 'tokens'},
    'two-letter words': {'reason', 'words'},
}
uppercaseWord = re.compile(r'[A-Z0-9_]+')


def refuseUnknownKeys(kind, value):
    if not isinstance(value, dict):
        raise ValueError(f'{kind} is not an object')
    unknown = sorted(set(value) - keys[kind])
    if unknown:
        raise ValueError(f'{kind} holds keys this generator does not read: {", ".join(unknown)}')


def table(name, words):
    lines = [f'export const {name}: readonly string[] = [']
    for word in words:
        if not isinstance(word, str) or not uppercaseWord.fullmatch(word):
            raise ValueError(f'{name}: {word!r} is not an uppercase word')
        lines.append(f"    '{word}',")
    lines.append('];')
    return '\n'.join(lines) + '\n'


def generate(source):
    vocabulary = json.loads(source.read_text(encoding='utf-8'))
    refuseUnknownKeys('vocabulary', vocabulary)
    allowed = []
    for group in vocabulary.get('allowed', []):
        refuseUnknownKeys('allowed group', group)
        allowed.extend(group.get('tokens', []))
    twoLetterWords = vocabulary.get('shoutedTwoLetterWords', {})
    refuseUnknownKeys('two-letter words', twoLetterWords)
    if not allowed or not twoLetterWords.get('words'):
        raise ValueError(
            f'{source}: {len(allowed)} allowed tokens and {len(twoLetterWords.get("words", []))} two-letter words, '
            'expected both'
        )
    return (
        '// Reads: cohere policy/Shouting.json, through internal/text_rules/shouting/vocabulary.go.\n'
        f'// Regenerate: python3 {generator}\n'
        + table('allowedUppercaseTokens', allowed)
        + '\n'
        + table('shoutedTwoLetterWords', twoLetterWords['words'])
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument('--source', type=pathlib.Path, default=repository / 'cohere/policy/Shouting.json')
    parser.add_argument('--output', type=pathlib.Path, default=rule / 'policy_data.a')
    parser.add_argument('--check', action='store_true', help='compare the tables instead of writing them')
    arguments = parser.parse_args()
    try:
        text = generate(arguments.source)
    except (OSError, ValueError) as error:
        print(f'generate.py: {error}', file=sys.stderr)
        return 1
    if not arguments.check:
        arguments.output.write_text(text, encoding='utf-8')
        return 0
    if arguments.output.read_text(encoding='utf-8') != text:
        print(f'generate.py: generated vocabulary changed: {arguments.output}', file=sys.stderr)
        return 1
    return 0


if __name__ == '__main__':
    sys.exit(main())
