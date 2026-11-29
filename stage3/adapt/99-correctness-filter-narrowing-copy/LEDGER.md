# Filter narrowing copy ledger

#ev14ch9, road C. JavaScript-changing. Replace calls resolved to original
mutable narrowing overloads 1 and 5 with internal helpers that return fresh
arrays. The optional helper preserves undefined input. Remove signatures 1
and 5 after migrating their calls.
