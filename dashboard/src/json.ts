/** parseJSON is text as JSON, or why it isn't — for the JSON editors. */
export function parseJSON<T>(text: string): { value?: T; error?: string } {
    try {
        return { value: JSON.parse(text) as T };
    } catch (err) {
        return { error: (err as Error).message };
    }
}

export const pretty = (v: unknown) => JSON.stringify(v, null, 2);
