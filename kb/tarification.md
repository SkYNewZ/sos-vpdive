---
id: tarification
titre: Fonctionnement de la tarification au Centre de plongée du Pradet
index: Prix d’une plongée ou d’un carnet, crédit et débits en euros, tarifs des membres actifs et de leurs invités.
categories: [carnet, paiement]
liens_vpdive: [paiements, tarifs]
---

## Réponse adhérent

Les plongées à la carte sont réservées aux adhérents à jour de leur licence. Le baptême est à part : 65 €, sans adhésion ni licence.

Le prix d'une plongée dépend de ton niveau et de ta carte de plongées :

| Ton cas | Prix d'une plongée | Comment elle est réglée |
|---|---|---|
| Niveau 1 et 2, sans carte | 37 € | en ligne, à l'inscription |
| Niveau 3 et plus, sans carte | 32 € | en ligne, à l'inscription |
| Niveau 1 et 2, avec une carte de ton niveau | 30 € | débitée de ta carte |
| Niveau 3 et plus, avec une carte de ton niveau | 25 € | débitée de ta carte |

Une carte crédite un montant sur ton compte VPDive, et chaque plongée en retire son prix :

| Carte | Prix | Montant crédité | Soit par plongée |
|---|---|---|---|
| 5 plongées, niveau 1 et 2 | 165 € | 150 € | 33 € |
| 10 plongées, niveau 1 et 2 | 300 € | 300 € | 30 € |
| 5 plongées, niveau 3 et plus | 135 € | 125 € | 27 € |
| 10 plongées, niveau 3 et plus | 250 € | 250 € | 25 € |

La carte de 5 coûte un peu plus que ce qu'elle crédite : c'est l'écart de prix avec la carte de 10.

Dans VPDive, ce qu'il reste sur ta carte s'affiche en négatif sous « reste à payer ». Ce n'est pas une dette mais ton avoir, comme l'explique la fiche « Mon carnet affiche un montant négatif en « reste à payer » ».

```mermaid
flowchart TD
  accTitle: Le prix de ta plongée
  accDescr: Les plongées à la carte sont réservées aux adhérents à jour de leur licence, le baptême est à part à 65 €. Avec une carte de plongées de ton niveau, une plongée coûte 30 € en niveau 1 et 2 et 25 € en niveau 3 et plus, débités de ta carte. Sans carte, elle coûte 37 € en niveau 1 et 2 et 32 € en niveau 3 et plus, payés en ligne.
  inscription([Tu t'inscris à une plongée]) --> adherent{Adhérent à jour<br/>de ta licence ?}
  adherent -- non --> refus[Plongées réservées aux adhérents<br/>baptême à part : 65 €]
  adherent -- oui --> carte{Une carte de plongées<br/>de ton niveau ?}
  carte -- oui --> avec[Niveau 1 et 2 : 30 €<br/>Niveau 3 et plus : 25 €<br/>débités de ta carte]
  carte -- non --> sans[Niveau 1 et 2 : 37 €<br/>Niveau 3 et plus : 32 €<br/>payés en ligne]
```

## Procédure résolveur

1. Dans VPDive, chaque activité porte deux produits : « Plongée unitaire N1 et N2 », à 50 € par défaut, et « Plongée unitaire N3 et + », à 45 € par défaut. Ces prix concernent les non-adhérents, que le club refuse.
2. Pour un adhérent, des plans tarifaires remplacent ce prix. « Plongée sans carnet » : 35 € en niveau 1 et 2, 32 € en niveau 3 et plus. « Avec carnet » et « avec carnet 5 plongées », pour qui a acheté la Carte 10 ou la Carte 5 de son niveau : 30 € en niveau 1 et 2, 25 € en niveau 3 et plus.
3. VPDive débite le montant du plan, en argent ou sur la carte.

Les membres actifs sont les adhérents du groupe « Membres actifs » de VPDive, que la liste des membres donne dans sa colonne « Organisation ». Leur régime change au 01/01/2027.

Pour une carte achetée jusqu'au 31/12/2026, deux plans leur sont réservés :

| Plan VPDive | Produit | Prix pour un membre actif |
|---|---|---|
| « Si membre actif, carnet à prix réduit » | Carte 10 plongées niveau 3 et + | 220 € pour un achat jusqu'au 31/12/2026 ; la carte crédite quand même 250 € |
| « Plongée avec carnet membre actif », une fois cette carte achetée | Plongée unitaire N1 et N2, Plongée unitaire N3 et + | 0 € |

Une fois cette carte achetée, un membre actif paie donc 0 € chacune de ses propres plongées, quel qu'en soit le type. Le reste attendu sur sa carte est son crédit de 250 €, moins les autres produits réglés avec, comme les plongées de ses invités. Une demande qui le concerne porte le plus souvent sur ses autres produits : ses invités, les baptêmes qu'il encadre, un supplément distance.

À partir du 01/01/2027, le membre actif paie 280 €, par un produit dédié que VPDive ouvre à la seule section « Membres actifs », un achat par saison. Ce n'est plus du prépayé : il n'y a plus d'avoir à gérer, donc pas de reste attendu à calculer. Trois points sont à confirmer avec le trésorier : ce qu'un membre actif paie alors pour chacune de ses propres plongées, comment se règlent les produits de ses invités, et ce que devient le crédit restant d'une carte achetée jusqu'au 31/12/2026.

Avec une carte achetée jusqu'au 31/12/2026, un résolveur ou un administrateur VPDive met lui-même dans le panier du membre actif les produits de ses invités :

| Produit | Prix |
|---|---|
| Baptême unitaire invité de membre actif | 40 € |
| Plongée unitaire invité de membre actif | 25 € |

Quand la liste des membres n'a pas de colonne « Organisation », les données ne permettent pas de savoir qui est membre actif.

Anomalies à repérer :

- un montant débité hors de la grille, par exemple 2 €, ou 50 € sur une carte ;
- une plongée d'un membre actif, pour lui-même, débitée à plus de 0 € alors qu'il a acheté sa Carte 10 niveau 3 et plus au plus tard le 31/12/2026 ;
- un invité de membre actif facturé hors de son prix, par exemple un baptême à 30 € au lieu de 40 €, quand ce membre a une carte achetée jusqu'au 31/12/2026 ;
- une Carte 10 niveau 3 et plus payée 220 €, jusqu'au 31/12/2026, par un adhérent qui n'est pas dans « Membres actifs » ;
- le plan « Plongée sans carnet » débite 35 € en niveau 1 et 2 alors que la page Tarifs, relue le 23/12/2026, annonce 37 € : écart connu, à corriger dans VPDive ;
- la condition « a acheté la carte » reste vraie quand la carte est vide ou date d'une saison passée, donc l'adhérent garde le tarif carnet. C'est un trou de configuration, à signaler au trésorier.

Pour vérifier et corriger :

1. Pour savoir sur quelle carte une plongée a été débitée : le bloc « Cartes VPDive » de la demande liste chaque carte avec chaque débit (sortie, date, montant, qui, quand). Pour vérifier un total partiel ou corriger, page Paiements de VPDive : filtrer sur l'adhérent, déplier le panier de la carte, survoler le « i » ; la date de la ligne est celle de l'inscription.
2. Pour corriger un débit : recréditer la carte du bon montant (une ligne négative) avec un commentaire qui dit pourquoi.
