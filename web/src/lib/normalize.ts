/**
 * Light text normaliser for search in the browser.
 *
 * It is NOT the strict WER normaliser from DESIGN.md section 3.2 (that one lives in Go and
 * Python). It only makes the query match `text_norm`: Unicode NFC, lower case Latin,
 * no punctuation (this includes the Bangla danda "।"), no zero-width joiners, single spaces.
 */
export function normalizeForSearch(text: string): string {
  return text
    .normalize("NFC")
    .toLowerCase()
    .replace(/[‌‍​﻿]/g, "")
    .replace(/[\p{P}\p{S}]+/gu, " ")
    .replace(/\s+/g, " ")
    .trim();
}
