import json, sys, jsonschema
schema = json.load(open(sys.argv[1]))
doc = json.load(open(sys.argv[2]))
cls = jsonschema.validators.validator_for(schema)
print("validator:", cls.__name__, "uri-reference checker present:", "uri-reference" in cls.FORMAT_CHECKER.checkers)
errs = list(cls(schema, format_checker=cls.FORMAT_CHECKER).iter_errors(doc))
for e in errs:
    print("ERROR", list(e.absolute_path), e.message)
print("errors:", len(errs))
