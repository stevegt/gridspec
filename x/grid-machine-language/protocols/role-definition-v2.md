# Role definition v2

A role definition is `grid([pCID, name])`, where `name` is trimmed nonempty
UTF-8 and unique in a program. Programs import its CID; a run context
separately binds that role to an agent public key. Possessing the role block
does not grant authority to sign for that agent.
