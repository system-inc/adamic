"""Find what a Go package declares, wherever its files keep it, so the census overlays edit lowering's source by
declaration, not by file and position.

A declaration is named by its header, the start of its first line as gofmt writes it: 'func Lower(',
'func (lowering *lowering) expression(', 'type lowering struct {'. gofmt starts every top-level declaration at a
line's start and closes a function or struct with a brace alone at a line's start, so a declaration's text runs
from its header to the first such brace after it. overlay_text's anchor tests read the package the same way.
"""
import pathlib
import re


def go_files(directory):
    """The package's non-test Go files, in name order."""
    return sorted(path for path in pathlib.Path(directory).glob('*.go') if not path.name.endswith('_test.go'))


def header_at(text, header):
    """Each offset where a line of text starts with header."""
    return [match.start() for match in re.finditer('^' + re.escape(header), text, re.M)]


def span(text, header):
    """(start, end) of the one declaration header opens in text, from its header to its closing brace's line end."""
    starts = header_at(text, header)
    assert len(starts) == 1, ('declaration', header, len(starts))
    line_end = text.find('\n', starts[0])
    line = text[starts[0]:len(text) if line_end < 0 else line_end]
    if line.rstrip().endswith('}') and line.count('{') == line.count('}'):
        # A declaration gofmt keeps on one line, such as a wrapper this script appended.
        return starts[0], len(text) if line_end < 0 else line_end
    close = text.find('\n}', starts[0])
    assert close >= 0, ('declaration without a closing brace', header)
    end = text.find('\n', close + 1)
    return starts[0], len(text) if end < 0 else end


def doc_start(text, start):
    """Where the comment lines directly above the declaration at start begin, or start when there are none."""
    lines = text[:start].split('\n')[:-1]
    taken = 0
    while lines and lines[-1].startswith('//'):
        taken += len(lines.pop()) + 1
    return start - taken


class Package:
    """A Go package's files, read once and edited in memory, each edit finding its declaration in whichever file
    declares it. name is the package's path within the repository, as the overlay names its files."""

    def __init__(self, repository, name):
        self.repository = pathlib.Path(repository)
        self.name = name
        self.texts = {path.name: path.read_text() for path in go_files(self.repository / name)}
        self.edited = set()

    def path(self, file):
        return self.name + '/' + file

    def declaring(self, header):
        """The one file that declares header."""
        files = [file for file, text in self.texts.items() if header_at(text, header)]
        assert len(files) == 1, ('files declaring', header, files)
        return files[0]

    def declares(self, header):
        return any(header_at(text, header) for text in self.texts.values())

    def text(self, file):
        return self.texts[file]

    def replace_file(self, file, text):
        self.texts[file] = text
        self.edited.add(file)

    def declaration(self, header):
        file = self.declaring(header)
        start, end = span(self.texts[file], header)
        return self.texts[file][start:end]

    def edit(self, header, change):
        """Replace the declaration header opens with change(its text)."""
        file = self.declaring(header)
        text = self.texts[file]
        start, end = span(text, header)
        self.replace_file(file, text[:start] + change(text[start:end]) + text[end:])
        return file

    def remove(self, header):
        """Delete the declaration header opens, with its doc comment."""
        file = self.declaring(header)
        text = self.texts[file]
        start, end = span(text, header)
        start = doc_start(text, start)
        self.replace_file(file, text[:start] + text[end + 1:])
        return file

    def append(self, header, source):
        """Add source at the end of the file that declares header."""
        file = self.declaring(header)
        self.replace_file(file, self.texts[file] + source)
        return file


def replace_once(text, old, new, what=None):
    assert text.count(old) == 1, (what or old, text.count(old))
    return text.replace(old, new, 1)


def ensure_import(text, path):
    """text with path imported, for an edit that brings a package the file didn't use; import_clean drops it again
    when nothing uses it."""
    quoted = '"' + path + '"'
    if re.search(r'^\s*(\w+\s+)?' + re.escape(quoted) + r'\s*$', text, re.M):
        return text
    block = re.search(r'^import \($', text, re.M)
    if block:
        return text[:block.end()] + '\n\t' + quoted + text[block.end():]
    package = re.search(r'^package \w+$', text, re.M)
    return text[:package.end()] + '\n\nimport ' + quoted + text[package.end():]
