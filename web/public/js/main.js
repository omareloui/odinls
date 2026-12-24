function parseMoney(str) {
  const numStr = String(str).replace(/[^0-9.]/g, "");
  if (!numStr) {
    return NaN;
  }
  return parseFloat(numStr);
}

function calculateItemPrice(products, item) {
  const customPrice = item.custom_price?.value;
  if (customPrice) {
    const num = parseMoney(customPrice);
    if (!Number.isNaN(num)) {
      return num;
    }
  }
  // Items that keep their variant (and custom pieces) keep their stored
  // price, personalization surcharge included.
  if (
    item.snapshot_price &&
    (item.custom || (item.id?.value && item.variant_id?.value === item.snapshot_variant))
  ) {
    return item.snapshot_price;
  }
  const prodId = item.product_id?.value;
  const varId = item.variant_id?.value;
  if (!varId || !prodId) return 0;
  const prod = products.find((x) => x.id === prodId);
  if (!prod) return 0;
  const variant = prod.variants.find((x) => x.id === varId);
  return variant?.price || 0;
}

function calculateItemTotal(products, item) {
  const itemPrice = calculateItemPrice(products, item);
  const quantity = parseInt(item.quantity?.value || "1");
  return itemPrice * quantity;
}

// Mirrors order.Order.TotalPrice on the server.
function calculateSubtotal(products, items, priceAddons) {
  let subtotal = 0;
  items.forEach((item) => (subtotal += calculateItemTotal(products, item)));

  let total = 0;
  const pct = { fees: 0, taxes: 0, shipping: 0, discount: 0 };

  priceAddons.forEach((addon) => {
    const amount = parseMoney(addon.amount?.value || "");
    const kind = addon.kind?.value?.toLowerCase();
    if (!kind || !amount || Number.isNaN(amount)) {
      return;
    }

    if (!addon.is_percentage?.value) {
      total += kind === "discount" ? -amount : amount;
      return;
    }
    if (kind in pct) {
      pct[kind] = amount / 100;
    }
  });

  total += subtotal;
  total += subtotal * pct.fees;
  total += subtotal * pct.shipping;
  total -= subtotal * pct.discount;
  total += total * pct.taxes;

  return total;
}
