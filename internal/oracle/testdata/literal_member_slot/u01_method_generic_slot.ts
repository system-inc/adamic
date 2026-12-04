interface Logger {
    log: <U>(x: U) => void;
}
const logger: Logger = {
    log(x: unknown): void {
        console.log('1');
    },
};
logger.log(2);
