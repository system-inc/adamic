import { other } from '../e02_class_exported_library_callback.ts';
export function callBack(substring: string): string {
    return other() + substring;
}
