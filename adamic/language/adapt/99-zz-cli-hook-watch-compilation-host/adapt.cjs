'use strict';
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const ts = require('../../api/node_modules/typescript');

const pins = {
    'executeCommandLine.ts': {
        updateCreateProgram: `function updateCreateProgram<T extends BuilderProgram>(sys: System, host: { createProgram: CreateProgram<T>; }, isBuildMode: boolean) {
    const compileUsingBuilder = host.createProgram;
    host.createProgram = (rootNames, options, host, oldProgram, configFileParsingDiagnostics, projectReferences) => {
        Debug.assert(rootNames !== undefined || (options === undefined && !!oldProgram));
        if (options !== undefined) {
            enableStatisticsAndTracing(sys, options, isBuildMode);
        }
        return compileUsingBuilder(rootNames, options, host, oldProgram, configFileParsingDiagnostics, projectReferences);
    };
}`,
        updateWatchCompilationHost: `function updateWatchCompilationHost(
    sys: System,
    cb: ExecuteCommandLineCallbacks,
    watchCompilerHost: WatchCompilerHost<EmitAndSemanticDiagnosticsBuilderProgram>,
) {
    watchCompilerHost.jsDocParsingMode = defaultJSDocParsingMode;
    updateCreateProgram(sys, watchCompilerHost, /*isBuildMode*/ false);
    const watchCompilerHostView: { readonly afterProgramCreate?: (typeof watchCompilerHost)["afterProgramCreate"] } = watchCompilerHost;
    const emitFilesUsingBuilder = watchCompilerHostView.afterProgramCreate!; // TODO: GH#18217
    watchCompilerHost.afterProgramCreate = builderProgram => {
        emitFilesUsingBuilder(builderProgram);
        reportStatistics(sys, builderProgram.getProgram(), /*solutionPerformance*/ undefined);
        cb(builderProgram);
    };
}`,
        createWatchOfConfigFile: `function createWatchOfConfigFile(
    system: System,
    cb: ExecuteCommandLineCallbacks,
    reportDiagnostic: DiagnosticReporter,
    configParseResult: ParsedCommandLine,
    optionsToExtend: CompilerOptions,
    watchOptionsToExtend: WatchOptions | undefined,
    extendedConfigCache: Map<string, ExtendedConfigCacheEntry>,
) {
    const watchCompilerHost = createDefaultWatchCompilerHostOfConfigFile({
        configFileName: configParseResult.options.configFilePath!,
        optionsToExtend,
        watchOptionsToExtend,
        system,
        reportDiagnostic,
        reportWatchStatus: createWatchStatusReporter(system, configParseResult.options),
    });
    updateWatchCompilationHost(system, cb, watchCompilerHost);
    watchCompilerHost.configFileParsingResult = configParseResult;
    watchCompilerHost.extendedConfigCache = extendedConfigCache;
    return createWatchProgram(watchCompilerHost);
}`,
        createWatchOfFilesAndCompilerOptions: `function createWatchOfFilesAndCompilerOptions(
    system: System,
    cb: ExecuteCommandLineCallbacks,
    reportDiagnostic: DiagnosticReporter,
    rootFiles: string[],
    options: CompilerOptions,
    watchOptions: WatchOptions | undefined,
) {
    const watchCompilerHost = createDefaultWatchCompilerHostOfFilesAndCompilerOptions({
        rootFiles,
        options,
        watchOptions,
        system,
        reportDiagnostic,
        reportWatchStatus: createWatchStatusReporter(system, options),
    });
    updateWatchCompilationHost(system, cb, watchCompilerHost);
    return createWatchProgram(watchCompilerHost);
}`,
    },
    'watch.ts': {
        createDefaultWatchCompilerHostOfConfigFile: `export function createDefaultWatchCompilerHostOfConfigFile({
    configFileName,
    optionsToExtend,
    watchOptionsToExtend,
    extraFileExtensions,
    system: inputSystem,
    reportDiagnostic,
    reportWatchStatus,
}: {
    configFileName: string;
    optionsToExtend?: CompilerOptions | undefined;
    watchOptionsToExtend?: WatchOptions | undefined;
    extraFileExtensions?: readonly FileExtensionInfo[];
    system: System;
    reportDiagnostic?: DiagnosticReporter | undefined;
    reportWatchStatus?: WatchStatusReporter | undefined;
}): WatchCompilerHostOfConfigFile<EmitAndSemanticDiagnosticsBuilderProgram> {
    const system = inputSystem;
    const diagnosticReporter = reportDiagnostic || createDiagnosticReporter(system);
    const write = (s: string) => system.write(s + system.newLine);
    const getDefaultLibLocation = memoize(() => getDirectoryPath(normalizePath(system.getExecutingFilePath())));
    const getCurrentDirectory = memoize(() => system.getCurrentDirectory());
    const realpath = system.realpath?.bind(system);
    const getEnvironmentVariable = system.getEnvironmentVariable?.bind(system);
    const createHash = system.createHash?.bind(system);
    const storeSignatureInfo = system.storeSignatureInfo;
    const now = system.now?.bind(system);
    const watcher = createWatchHost(system, reportWatchStatus || createWatchStatusReporter(system));
    const onWatchStatusChange = watcher.onWatchStatusChange;
    const watchFile = watcher.watchFile;
    const watchDirectory = watcher.watchDirectory;
    const setTimeout = watcher.setTimeout;
    const clearTimeout = watcher.clearTimeout;
    const preferNonRecursiveWatch = watcher.preferNonRecursiveWatch;
    let result: WatchCompilerHostOfConfigFile<EmitAndSemanticDiagnosticsBuilderProgram>;
    const host: WatchCompilerHostOfConfigFile<EmitAndSemanticDiagnosticsBuilderProgram> = {
        useCaseSensitiveFileNames: () => system.useCaseSensitiveFileNames,
        getNewLine: () => system.newLine,
        getCurrentDirectory,
        getDefaultLibLocation,
        getDefaultLibFileName: options => combinePaths(getDefaultLibLocation(), getDefaultLibFileName(options)),
        fileExists: path => system.fileExists(path),
        readFile: (path, encoding) => system.readFile(path, encoding),
        directoryExists: path => system.directoryExists(path),
        getDirectories: path => system.getDirectories(path),
        readDirectory: (path, extensions, exclude, include, depth) => system.readDirectory(path, extensions, exclude, include, depth),
        realpath,
        getEnvironmentVariable,
        trace: s => system.write(s + system.newLine),
        createDirectory: path => system.createDirectory(path),
        writeFile: (path, data, writeByteOrderMark) => system.writeFile(path, data, writeByteOrderMark),
        createHash,
        createProgram: (rootNames, options, host, oldProgram, configFileParsingDiagnostics, projectReferences) => createEmitAndSemanticDiagnosticsBuilderProgram(rootNames, options, host, oldProgram, configFileParsingDiagnostics, projectReferences),
        storeSignatureInfo,
        now,
        onWatchStatusChange,
        watchFile,
        watchDirectory,
        setTimeout,
        clearTimeout,
        preferNonRecursiveWatch,
        afterProgramCreate: builderProgram => {
            const compilerOptions = builderProgram.getCompilerOptions();
            const newLine = getNewLineCharacter(compilerOptions);
        
            emitFilesAndReportErrors(
                builderProgram,
                diagnosticReporter,
                write,
                errorCount =>
                    result.onWatchStatusChange!(
                        createCompilerDiagnostic(getWatchErrorSummaryDiagnosticMessage(errorCount), errorCount),
                        newLine,
                        compilerOptions,
                        errorCount,
                    ),
            );
        },
        onUnRecoverableConfigFileDiagnostic: diagnostic => reportUnrecoverableDiagnostic(system, diagnosticReporter, diagnostic),
        configFileName,
        optionsToExtend,
        watchOptionsToExtend,
        extraFileExtensions,
    };
    result = host;
    return host;
}`,
        createDefaultWatchCompilerHostOfFilesAndCompilerOptions: `export function createDefaultWatchCompilerHostOfFilesAndCompilerOptions({
    rootFiles,
    options,
    watchOptions,
    projectReferences,
    system: inputSystem,
    reportDiagnostic,
    reportWatchStatus,
}: {
    rootFiles: string[];
    options: CompilerOptions;
    watchOptions: WatchOptions | undefined;
    projectReferences?: readonly ProjectReference[];
    system: System;
    reportDiagnostic?: DiagnosticReporter | undefined;
    reportWatchStatus?: WatchStatusReporter | undefined;
}): WatchCompilerHostOfFilesAndCompilerOptions<EmitAndSemanticDiagnosticsBuilderProgram> {
    const system = inputSystem;
    const diagnosticReporter = reportDiagnostic || createDiagnosticReporter(system);
    const write = (s: string) => system.write(s + system.newLine);
    const getDefaultLibLocation = memoize(() => getDirectoryPath(normalizePath(system.getExecutingFilePath())));
    const getCurrentDirectory = memoize(() => system.getCurrentDirectory());
    const realpath = system.realpath?.bind(system);
    const getEnvironmentVariable = system.getEnvironmentVariable?.bind(system);
    const createHash = system.createHash?.bind(system);
    const storeSignatureInfo = system.storeSignatureInfo;
    const now = system.now?.bind(system);
    const watcher = createWatchHost(system, reportWatchStatus || createWatchStatusReporter(system));
    const onWatchStatusChange = watcher.onWatchStatusChange;
    const watchFile = watcher.watchFile;
    const watchDirectory = watcher.watchDirectory;
    const setTimeout = watcher.setTimeout;
    const clearTimeout = watcher.clearTimeout;
    const preferNonRecursiveWatch = watcher.preferNonRecursiveWatch;
    let result: WatchCompilerHostOfFilesAndCompilerOptions<EmitAndSemanticDiagnosticsBuilderProgram>;
    const host: WatchCompilerHostOfFilesAndCompilerOptions<EmitAndSemanticDiagnosticsBuilderProgram> = {
        useCaseSensitiveFileNames: () => system.useCaseSensitiveFileNames,
        getNewLine: () => system.newLine,
        getCurrentDirectory,
        getDefaultLibLocation,
        getDefaultLibFileName: options => combinePaths(getDefaultLibLocation(), getDefaultLibFileName(options)),
        fileExists: path => system.fileExists(path),
        readFile: (path, encoding) => system.readFile(path, encoding),
        directoryExists: path => system.directoryExists(path),
        getDirectories: path => system.getDirectories(path),
        readDirectory: (path, extensions, exclude, include, depth) => system.readDirectory(path, extensions, exclude, include, depth),
        realpath,
        getEnvironmentVariable,
        trace: s => system.write(s + system.newLine),
        createDirectory: path => system.createDirectory(path),
        writeFile: (path, data, writeByteOrderMark) => system.writeFile(path, data, writeByteOrderMark),
        createHash,
        createProgram: (rootNames, options, host, oldProgram, configFileParsingDiagnostics, projectReferences) => createEmitAndSemanticDiagnosticsBuilderProgram(rootNames, options, host, oldProgram, configFileParsingDiagnostics, projectReferences),
        storeSignatureInfo,
        now,
        onWatchStatusChange,
        watchFile,
        watchDirectory,
        setTimeout,
        clearTimeout,
        preferNonRecursiveWatch,
        afterProgramCreate: builderProgram => {
            const compilerOptions = builderProgram.getCompilerOptions();
            const newLine = getNewLineCharacter(compilerOptions);
        
            emitFilesAndReportErrors(
                builderProgram,
                diagnosticReporter,
                write,
                errorCount =>
                    result.onWatchStatusChange!(
                        createCompilerDiagnostic(getWatchErrorSummaryDiagnosticMessage(errorCount), errorCount),
                        newLine,
                        compilerOptions,
                        errorCount,
                    ),
            );
        },
        rootFiles,
        options,
        watchOptions,
        projectReferences,
    };
    result = host;
    return host;
}`,
    },
};
const normalize = (text) => text.replaceAll('\r\n', '\n');
const callback = '(builderProgram: EmitAndSemanticDiagnosticsBuilderProgram) => void';
const parameter = `wrapAfterProgramCreate?: (original: ${callback}) => ${callback}`;
const callers = ['createWatchOfConfigFile', 'createWatchOfFilesAndCompilerOptions'];
const twins = ['createDefaultWatchCompilerHostOfConfigFile', 'createDefaultWatchCompilerHostOfFilesAndCompilerOptions'];
const cli = 'executeCommandLine.ts';

function parse(file, text) {
    const source = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);
    assert.equal(source.parseDiagnostics.length, 0, file);
    return source;
}

function owner(source, name) {
    const matches = source.statements.filter(
        (node) => ts.isFunctionDeclaration(node) && node.name?.text === name && node.body,
    );
    assert.equal(matches.length, 1, name);
    return matches[0];
}

function walk(root, predicate) {
    const matches = [];
    function visit(node) {
        if(predicate(node)) matches.push(node);
        ts.forEachChild(node, visit);
    }
    visit(root);
    return matches;
}

function pin(source, file) {
    for(const [name, text] of Object.entries(pins[file])) {
        assert.equal(normalize(owner(source, name).getText()), text, name);
    }
}

function one(text, old, replacement) {
    assert.equal(text.split(old).length, 2, old);
    return text.replace(old, replacement);
}

function wrapper(node) {
    const write = node.body.statements.at(-1);
    assert(ts.isExpressionStatement(write) && ts.isBinaryExpression(write.expression));
    assert.equal(write.expression.left.getText(), 'watchCompilerHost.afterProgramCreate');
    assert.equal(write.expression.operatorToken.kind, ts.SyntaxKind.EqualsToken);
    const arrow = write.expression.right;
    assert(ts.isArrowFunction(arrow) && ts.isBlock(arrow.body));
    assert.equal(walk(arrow, (node) => node.kind === ts.SyntaxKind.ThisKeyword).length, 0);
    return arrow;
}

function changeCli(source) {
    const setup = owner(source, 'updateWatchCompilationHost');
    const old = wrapper(setup);
    const statements = old.body.statements.map((node) => node.getText());
    assert.equal(statements[0], 'emitFilesUsingBuilder(builderProgram);');
    const factory = `(emitFilesUsingBuilder: ${callback}) => (builderProgram: EmitAndSemanticDiagnosticsBuilderProgram) => {
        ${statements[0]}
        ${statements[1].replace('reportStatistics(sys,', 'reportStatistics(system,')}
        ${statements[2]}
    }`;
    return [
        [setup, ''],
        ...callers.map((name) => {
            const node = owner(source, name);
            return [
                node,
                one(
                    normalize(node.getText()),
                    '    });\n    updateWatchCompilationHost(system, cb, watchCompilerHost);',
                    `    }, ${factory});
    watchCompilerHost.jsDocParsingMode = defaultJSDocParsingMode;
    updateCreateProgram(system, watchCompilerHost, /*isBuildMode*/ false);`,
                ),
            ];
        }),
    ];
}

function changeTwins(source) {
    return twins.map((name) => {
        const node = owner(source, name);
        const literal = node.body.statements.at(-3).declarationList.declarations[0].initializer;
        assert(ts.isObjectLiteralExpression(literal));
        const slot = literal.properties.find((prop) => prop.name.getText() === 'afterProgramCreate');
        assert(ts.isPropertyAssignment(slot) && ts.isArrowFunction(slot.initializer));
        const body = normalize(slot.initializer.body.getText()).replace(/^ {4}/gm, '').replace(/^ +$/gm, '');
        const original = `    const afterProgramCreate = (builderProgram: EmitAndSemanticDiagnosticsBuilderProgram) => ${body};`;
        let text = normalize(node.getText());
        text = one(text, '})' + ': WatchCompilerHost', `}, ${parameter}): WatchCompilerHost`);
        const selected =
            '    const afterProgramCreateCallback = wrapAfterProgramCreate ? wrapAfterProgramCreate(afterProgramCreate) : afterProgramCreate;';
        text = one(text, '    const host:', original + '\n' + selected + '\n    const host:');
        text = one(text, normalize(slot.getText()), 'afterProgramCreate: afterProgramCreateCallback');
        return [node, text];
    });
}

function adapt(tree) {
    const files = [cli, 'watch.ts'].map((file) => {
        const filename = path.join(tree, 'src/compiler', file);
        let text = fs.readFileSync(filename, 'utf8');
        const source = parse(file, text);
        pin(source, file);
        const newline = text.includes('\r\n') ? '\r\n' : '\n';
        const edits = file === cli ? changeCli(source) : changeTwins(source);
        for(const [node, replacement] of edits.sort(([a], [b]) => b.pos - a.pos)) {
            const start = node.getStart();
            const end = replacement ? node.end : node.end + 2 * newline.length;
            if(!replacement) assert.equal(text.slice(node.end, end), newline.repeat(2));
            text = text.slice(0, start) + replacement.replaceAll('\n', newline) + text.slice(end);
        }
        parse(file, text);
        return [filename, text];
    });
    for(const [filename, text] of files) fs.writeFileSync(filename, text);
}
module.exports = { adapt, callers, cli, normalize, owner, parse, pin, twins, walk, wrapper };
if(require.main === module) {
    assert.equal(ts.version, '6.0.3');
    assert.equal(process.argv.length, 3, 'usage: node adapt.cjs TREE');
    adapt(process.argv[2]);
}
