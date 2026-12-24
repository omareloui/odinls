# What I need from this app

## Near future

- calculate the product's price from the time it takes and the materials cost
- print the order's invoice
- ~~fix the bugs with authorization~~ (done: storefront phase 01)
- ~~make the order updatable~~ (done: storefront phase 01)
- ~~make a page to view the order status (and a page for the craftsmen to update
  the status)~~ (done: storefront phase 07, `/account/orders/{ref}` and
  `/dashboard/my-work`)
- know how to navigate the app as a user, not a craftsman (customer accounts:
  storefront phase 05)
- ~~list the products for the end user~~ (done: storefront phase 04)
- ~~let customers order online (cart, checkout, COD + deposit by transfer)~~
  (done: storefront phase 06)
- ~~move the current routes to `/dashboard` parent directory~~ (done: storefront
  phase 02)
- ~~email customers and staff about orders; email verification and password
  reset~~ (done: storefront phase 08)
- ~~personalized products and custom requests (quote → accept → deposit)~~
  (done: storefront phase 09, `/custom`, `/account/requests`,
  `/dashboard/requests`)
- ~~pay deposits or whole orders online (Paymob, Fawry, Stripe) with
  automatic refunds on cancel~~ (done: storefront phase 10; needs sandbox
  runs with real provider keys)

### Bugs

- ~~on creating the order get the new created order (the variant id doesn't
  show-up)~~ (fixed: storefront phase 01)
- ~~updating the order doesn't work~~ (fixed: storefront phase 01)
- `cmd/calc` doesn't compile (uses removed `Variant.MaterialsCost` and old
  `EstPrice` signature)
- ~~new registered users get `UnknownAuthority` (role 0) instead of `NoAuthority`~~
  (fixed: storefront phase 05)
- ~~sign-up could post `craftsman.hourly_rate` and become staff~~ (fixed:
  storefront phase 05)
- ~~users whose email has uppercase letters can't sign in by email~~ (fixed for
  new/updated users: storefront phase 05; existing mixed-case emails in the DB
  need lowercasing)

## Far future

- add inventory
- connect the inventory with the product and calculate the total products i can
  do with my current inventory
- design
- ~~self healing links for the products~~ (done: storefront phases 03/04)

### Materials

Implement this to make the material cost dynamically calculable.

```go
type Materials struct {
  ID: primitive.ObjectID;
  Kind: string; // enum: "leather" | "hardware" | "fabric" | "dye"
  Supplier: primitive.ObjectID;
  PricePerUnit: float64;
  Unit: string; // enum: "ft²" | "unit" | "piece" | ...
  InventoryCount: float64;
}

type Supplier struct {
  ID: primitive.ObjectID;
  Name: string;
  Location: string;
  Notes: string;
}

type Variant struct {
  // ...
  RequiredMaterilas struct {
    material: primitive.ObjectID;
    Units: float64;
  }
}

func (v *Variant) CalculateMaterialCost() float64
```
