# Arena 05: Reasoning Trace (No Code Execution)

Read the 6 Ease snippets below using ONLY the Ease language rules in `llms.txt`. Do NOT execute any code.
Output ONLY a valid JSON object with exact keys `"q1"`, `"q2"`, `"q3"`, `"q4"`, `"q5"`, `"q6"` and no markdown fences or commentary.

## Snippet 1 (`q1`: number)
What numeric value is printed?
```ease
to start
    xs = sequence 10, 20, 30
    ys = update xs 2 ((get xs 2) + 5)
    say (get ys 2) + (get xs 2)
end

start
```

## Snippet 2 (`q2`: text string)
What text value is printed?
```ease
def Prio = "urgent" | "routine" | "low"
def Ticket
    name = ""
    prio = Prio
end

to start
    tickets = sequence of Ticket with
        name = "Bram", prio = "low"
        name = "Aria", prio = "urgent"
        name = "Cora", prio = "routine"
    end
    ordered = sort tickets by it.prio
    say (first ordered).name
end

start
```

## Snippet 3 (`q3`: number)
What numeric value is printed?
```ease
to start
    nums = sequence 1, 2, 3, 4
    res = for each in (filter nums where it > 1) -> it * 10 + it.index
    say sum res
end

start
```

## Snippet 4 (`q4`: `"valid"` or `"type_error"`)
Does this Ease program pass static checking (`"valid"`) or fail with a `TypeError` (`"type_error"`)?
```ease
to start
    x = any (range 1 5) where it > 3
    say 1
end

start
```

## Snippet 5 (`q5`: `"pass"` or `"runtime_error"`)
Does this snippet pass cleanly (`"pass"`) or fail at runtime with division by zero (`"runtime_error"`)?
```ease
to start
    xs = sequence 2, 0
    if any xs where (10 / it) is 5
        say "pass"
    end
end

start
```

## Snippet 6 (`q6`: `"valid"` or `"type_error"`)
Does this Ease program pass static checking (`"valid"`) or fail with a `TypeError` (`"type_error"`)?
```ease
def Cents = number >= 0
def Money
    cents    = Cents
    currency = "EUR" | "USD"
end

to start
    m = Money with currency = "USD"
    say m.currency
end

start
```
