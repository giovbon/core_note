import { describe, expect, it } from "vitest";
import {
  formatVideoTimestamp,
  parseVideoTimestamp,
  parseYouTubeVideoId,
} from "./youtubeVideo";

describe("parseYouTubeVideoId", () => {
  it.each([
    ["https://www.youtube.com/watch?v=dQw4w9WgXcQ", "dQw4w9WgXcQ"],
    ["https://youtu.be/dQw4w9WgXcQ?t=186", "dQw4w9WgXcQ"],
    ["https://www.youtube.com/shorts/dQw4w9WgXcQ", "dQw4w9WgXcQ"],
    ["https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ", "dQw4w9WgXcQ"],
    ["youtube.com/live/dQw4w9WgXcQ", "dQw4w9WgXcQ"],
  ])("accepts %s", (url, expected) => {
    expect(parseYouTubeVideoId(url)).toBe(expected);
  });

  it.each([
    "",
    "https://notyoutube.com/watch?v=dQw4w9WgXcQ",
    "https://youtube.com/watch?v=short",
    "javascript:alert(1)",
    "https://youtube.com/embed/invalid",
  ])("rejects invalid video URL %s", (url) => {
    expect(parseYouTubeVideoId(url)).toBeNull();
  });
});

describe("video timestamps", () => {
  it.each([
    ["3:06", 186],
    ["00:03:06", 186],
    ["1:03:06", 3786],
    ["0:00", 0],
  ])("parses %s", (value, expected) => {
    expect(parseVideoTimestamp(value)).toBe(expected);
  });

  it.each(["3:6", "3:60", "1:60:00", "abc", "1:02:03:04", "169:00:00"])("rejects %s", (value) => {
    expect(parseVideoTimestamp(value)).toBeNull();
  });

  it("formats seconds as a clickable-note timestamp label", () => {
    expect(formatVideoTimestamp(186)).toBe("3:06");
    expect(formatVideoTimestamp(3786)).toBe("1:03:06");
  });
});
