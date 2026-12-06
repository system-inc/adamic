package main

// inventoryCache holds each cohere pin's inventory once it is read, so the references at one pin read it once.
type inventoryCache map[string]*inventory

// load is the inventory of cohere's sources at pin, read from root the first time it is asked for.
func (cache inventoryCache) load(root, pin string) (*inventory, error) {
	if cached := cache[pin]; cached != nil {
		return cached, nil
	}
	loaded, loadInventoryError := loadInventory(root, pin)
	if loadInventoryError != nil {
		return nil, loadInventoryError
	}
	cache[pin] = loaded
	return loaded, nil
}
