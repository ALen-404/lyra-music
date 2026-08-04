import { redirect } from "next/navigation";

/**
 * /lineage was this screen's address for the product's whole life, and the
 * README, the architecture doc and anything anyone bookmarked or sent a
 * colleague still point here. Renaming a route is free; breaking a link that
 * someone already shared is not.
 */
export default function LineageMoved() {
  redirect("/history");
}
