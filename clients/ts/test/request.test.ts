import { describe, expect, test } from "bun:test";
import { UnsupportedFunctionalityError, type LanguageModelV3CallOptions } from "@ai-sdk/provider";
import { toWireRequest } from "../src/request.ts";
import { readJSON, readRevived, roundTrip } from "./fixtures.ts";

describe("call options → wire", () => {
    test("matches the golden request helm's Go tests decode", async () => {
        const fixture = await readRevived<{ model: string; options: LanguageModelV3CallOptions }>(
            "wire/request-chat.options.json",
        );
        const want = await readJSON("wire/request-chat.json");
        expect(roundTrip(toWireRequest(fixture.model, fixture.options))).toEqual(want);
    });

    test("route moves out of providerOptions, and an empty rest is omitted", () => {
        const wire = toWireRequest("m", {
            prompt: [{ role: "user", content: [{ type: "text", text: "hi" }] }],
            providerOptions: { helm: { route: { only: ["vercel"] } } },
        });
        expect(wire.route).toEqual({ only: ["vercel"] });
        expect(wire.providerOptions).toBeUndefined();
    });

    test("tool results with content parts are refused before the call", () => {
        const options: LanguageModelV3CallOptions = {
            prompt: [
                {
                    role: "tool",
                    content: [
                        {
                            type: "tool-result",
                            toolCallId: "c1",
                            toolName: "shot",
                            output: { type: "content", value: [{ type: "text", text: "x" }] },
                        },
                    ],
                },
            ],
        };
        expect(() => toWireRequest("m", options)).toThrow(UnsupportedFunctionalityError);
    });
});
