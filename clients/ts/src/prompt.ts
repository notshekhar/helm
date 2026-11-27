// AI SDK prompt → wire prompt. Part names are the same on both sides; what
// changes is file data (bytes → base64, URL → { url }) and dropping fields
// helm doesn't take — it refuses unknown ones.
import {
    UnsupportedFunctionalityError,
    type LanguageModelV3DataContent,
    type LanguageModelV3Message,
    type LanguageModelV3Prompt,
    type LanguageModelV3ToolResultOutput,
} from "@ai-sdk/provider";
import { convertUint8ArrayToBase64 } from "@ai-sdk/provider-utils";
import type { WireFileData, WireMessage, WirePart } from "./wire.ts";

type AnyPart = Exclude<LanguageModelV3Message["content"], string>[number];

export function toWirePrompt(prompt: LanguageModelV3Prompt): WireMessage[] {
    return prompt.map(toWireMessage);
}

function toWireMessage(m: LanguageModelV3Message): WireMessage {
    const content = typeof m.content === "string" ? m.content : m.content.map(toWirePart);
    return { role: m.role, content, providerOptions: m.providerOptions };
}

function toWirePart(p: AnyPart): WirePart {
    switch (p.type) {
        case "text":
        case "reasoning":
            return { type: p.type, text: p.text, providerOptions: p.providerOptions };
        case "file":
            return {
                type: "file",
                mediaType: p.mediaType,
                filename: p.filename,
                data: toWireFileData(p.data),
                providerOptions: p.providerOptions,
            };
        case "tool-call":
            return {
                type: "tool-call",
                toolCallId: p.toolCallId,
                toolName: p.toolName,
                input: p.input,
                providerExecuted: p.providerExecuted,
                providerOptions: p.providerOptions,
            };
        case "tool-result":
            return {
                type: "tool-result",
                toolCallId: p.toolCallId,
                toolName: p.toolName,
                output: toWireOutput(p.output),
                providerOptions: p.providerOptions,
            };
        case "tool-approval-response":
            // The AI SDK only sends these for provider-executed tools, which
            // no helm upstream gates behind approval yet.
            throw new UnsupportedFunctionalityError({ functionality: "tool approval responses" });
    }
}

function toWireFileData(data: LanguageModelV3DataContent | URL): WireFileData {
    if (data instanceof URL) return { url: data.href };
    if (typeof data === "string") return { base64: data };
    return { base64: convertUint8ArrayToBase64(data) };
}

function toWireOutput(o: LanguageModelV3ToolResultOutput): WirePart["output"] {
    switch (o.type) {
        case "execution-denied":
            return { type: o.type, reason: o.reason };
        case "content":
            throw new UnsupportedFunctionalityError({ functionality: "tool results with content parts" });
        default:
            return { type: o.type, value: o.value };
    }
}
